package preview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type cleanupStore struct {
	testImages
	attempts map[string]int
	remove   func(context.Context, string) error
}

func (f *cleanupStore) Delete(ctx context.Context, ref blob.Ref) error {
	f.attempts[ref.ID()]++
	if f.remove != nil {
		return f.remove(ctx, ref.ID())
	}
	return nil
}

func TestSweepDueContinuesAcrossProjectsAndBatches(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	passDeadline, _ := ctx.Deadline()
	files := &cleanupStore{attempts: map[string]int{}, remove: func(attempt context.Context, id string) error {
		if id == "a" {
			if deadline, ok := attempt.Deadline(); !ok || !deadline.Before(passDeadline) {
				t.Fatal("one slow delete can exhaust the maintenance deadline")
			}
			return context.DeadlineExceeded
		}
		return nil
	}}
	s.blobs = files
	rows := []previewschema.PreviewShotCleanup{
		{FileID: "a", ProjectID: "A", DeleteAfter: 1},
		{FileID: "pending", ProjectID: "B", DeleteAfter: time.Now().Add(time.Hour).Unix()},
	}
	for i := range 51 {
		rows = append(rows, previewschema.PreviewShotCleanup{FileID: fmt.Sprintf("b-%02d", i), ProjectID: "B"})
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.maintain(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("missing cleanup error: %v", err)
		}
	}
	var left []previewschema.PreviewShotCleanup
	if err := db.Order("file_id").Find(&left).Error; err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || left[0].FileID != "a" || left[0].DeleteAfter != 0 || left[1] != rows[1] {
		t.Fatalf("expected only the failed claim and pending upload, got %v", left)
	}
	files.remove = nil
	if err := s.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if files.attempts["a"] != 3 || files.attempts["pending"] != 0 {
		t.Fatalf("unexpected attempts: %v", files.attempts)
	}
	for _, row := range rows[2:] {
		if got := files.attempts[row.FileID]; got != 1 {
			t.Fatalf("expected one delete for %q, got %d", row.FileID, got)
		}
	}
}

func TestRetireProjectRetriesOnlyFailedFiles(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	locked := errors.New("object locked")
	files := &cleanupStore{attempts: map[string]int{}, remove: func(_ context.Context, id string) error {
		if id == "locked" {
			return locked
		}
		return nil
	}}
	s.blobs = files
	if err := db.Create(&[]previewschema.PreviewShot{
		{RegistrationID: 1, ProjectID: "p", Version: "v1", Files: []blob.Ref{blob.MakeRef("small"), blob.MakeRef("locked"), blob.MakeRef("large")}},
		{RegistrationID: 2, ProjectID: "p", Version: "v2", Files: []blob.Ref{blob.MakeRef("other")}},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&previewschema.PreviewShotCleanup{FileID: "due", ProjectID: "p"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.RetireProject(ctx, "p", nil, true); !errors.Is(err, locked) {
		t.Fatalf("missing cleanup error: %v", err)
	}
	var left []previewschema.PreviewShot
	if err := db.Find(&left).Error; err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Version != "v1" || !slices.Equal(left[0].Files, []blob.Ref{blob.MakeRef("locked")}) {
		t.Fatalf("lost or stale retry references: %v", left)
	}
	for _, id := range []string{"small", "large", "other", "due"} {
		if files.attempts[id] != 1 {
			t.Fatalf("expected %q to be deleted on first pass: %v", id, files.attempts)
		}
	}
	files.remove = nil
	if err := s.collectRetired(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if files.attempts["locked"] != 2 || s.Thumbnail(ctx, 1).Version != "" {
		t.Fatal("failed cleanup did not complete on retry")
	}
}

func TestCleanupStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	files := &cleanupStore{attempts: map[string]int{}, remove: func(context.Context, string) error {
		cancel()
		return context.Canceled
	}}
	s.blobs = files
	if err := db.Create(&[]previewschema.PreviewShotCleanup{{FileID: "a"}, {FileID: "b"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.sweepDue(ctx, db); !errors.Is(err, context.Canceled) || len(files.attempts) != 1 {
		t.Fatalf("canceled cleanup attempted %v, returned %v", files.attempts, err)
	}
}

func TestRetiredCleanupPreservesConcurrentProgress(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	row := previewschema.PreviewShot{RegistrationID: 1, ProjectID: "p", Version: "v1", Files: []blob.Ref{blob.MakeRef("a"), blob.MakeRef("b"), blob.MakeRef("c")}}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	locked := errors.New("object locked")
	s.blobs = &cleanupStore{attempts: map[string]int{}, remove: func(_ context.Context, id string) error {
		if id == "b" {
			// A second cleaner already removed b and c from this same version.
			if err := db.Model(&row).Select("Files").Updates(&previewschema.PreviewShot{Files: []blob.Ref{blob.MakeRef("a")}}).Error; err != nil {
				t.Fatal(err)
			}
			return nil
		}
		return locked
	}}
	if err := s.collectRetired(t.Context(), 0); !errors.Is(err, locked) {
		t.Fatal(err)
	}
	var left previewschema.PreviewShot
	if err := db.First(&left).Error; err != nil || !slices.Equal(left.Files, []blob.Ref{blob.MakeRef("a")}) {
		t.Fatalf("concurrent cleanup was overwritten: %v, %v", left, err)
	}
}

func TestRetiredCleanupFailureDoesNotBlockRecovery(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&previewschema.SessionPreviewPort{ID: 2, SessionID: "active", Port: 3000}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]previewschema.PreviewShot{
		{RegistrationID: 1, ProjectID: "retired", LeaseUntil: 1, Files: []blob.Ref{blob.MakeRef("old")}},
		{RegistrationID: 2, ProjectID: "p", LeaseUntil: 2},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var recovered string
	s := New(db, nil, Options{Allocation: func(_ context.Context, id, _ string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
		recovered = id
		return conversationapi.ChatBinding{}, nil
	}})
	s.shots = make(chan struct{}, 1)
	locked := errors.New("object locked")
	files := &cleanupStore{attempts: map[string]int{}, remove: func(context.Context, string) error { return locked }}
	s.blobs = files
	if err := s.maintain(t.Context()); !errors.Is(err, locked) || files.attempts["old"] != 1 || recovered != "active" {
		t.Fatalf("recovery handled %q after attempts %v: %v", recovered, files.attempts, err)
	}
}

// A full queue of slow deletes must not consume every maintenance pass.
// Advance the real context deadlines on the test clock.
func TestMaintenanceResumesBothCleanupQueues(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	var rows []previewschema.PreviewShotCleanup
	for _, id := range []string{"a1", "a2", "a3", "a4", "b1"} {
		rows = append(rows, previewschema.PreviewShotCleanup{FileID: id, ProjectID: id[:1], DeleteAfter: 1})
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&previewschema.SessionPreviewPort{ID: 4, SessionID: "active", Port: 3000}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]previewschema.PreviewShot{
		{RegistrationID: 1, ProjectID: "a", Files: []blob.Ref{blob.MakeRef("r1"), blob.MakeRef("r2"), blob.MakeRef("r3")}},
		{RegistrationID: 2, ProjectID: "a", Files: []blob.Ref{blob.MakeRef("r4"), blob.MakeRef("sibling")}},
		{RegistrationID: 3, ProjectID: "b", Files: []blob.Ref{blob.MakeRef("other")}},
		{RegistrationID: 4, ProjectID: "live", LeaseUntil: 1},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var recovered string
	s := New(db, nil, Options{Allocation: func(_ context.Context, id, _ string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
		recovered = id
		return conversationapi.ChatBinding{}, nil
	}})
	s.shots = make(chan struct{}, 1)
	files := &cleanupStore{attempts: map[string]int{}, remove: func(ctx context.Context, id string) error {
		if id[0] == 'a' || id[0] == 'r' {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	s.blobs = files
	synctest.Test(t, func(t *testing.T) {
		for pass := 1; pass <= 3; pass++ {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			// Allow for nonzero work outside storage calls so the fourth
			// object is interrupted by the pass deadline, not its own timer.
			time.Sleep(time.Millisecond)
			err := s.maintain(ctx)
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) || recovered != "active" {
				t.Fatalf("pass %d recovered %q, error %v", pass, recovered, err)
			}
			if pass == 2 && files.attempts["r4"] != 1 {
				t.Fatalf("retired images never received a full pass: %v", files.attempts)
			}
		}
		checkCleanupRetry(t, s, files)
	})
}

func checkCleanupRetry(t *testing.T, s *Service, files *cleanupStore) {
	t.Helper()
	for _, id := range []string{"b1", "sibling", "other"} {
		if files.attempts[id] != 1 {
			t.Fatalf("expected %q to be cleaned once: %v", id, files.attempts)
		}
	}
	var claimed int64
	if err := s.db.Model(&previewschema.PreviewShotCleanup{}).Where("project_id = ? AND delete_after = 0", "a").Count(&claimed).Error; err != nil || claimed != 4 {
		t.Fatalf("lost or reopened deletion claims: %d (%v)", claimed, err)
	}
	files.remove = nil
	if err := s.maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a1", "r1"} {
		if files.attempts[id] != 2 {
			t.Fatalf("cursor did not wrap back to %q: %v", id, files.attempts)
		}
	}
}
