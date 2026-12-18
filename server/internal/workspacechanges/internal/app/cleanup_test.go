package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	changesstore "github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"github.com/google/uuid"
)

func TestArchiveCleanupFollowsRetentionAndOwnerCommit(t *testing.T) {
	ctx := t.Context()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	store, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	scope := api.Scope{Kind: api.SpaceOwner, OwnerID: "cleanup-run", Workspace: "sandbox", Repos: []api.Repo{{RepoDirName: "project"}}}
	base := changesstore.WorkspaceChangeBaseline{OwnerKind: models.WorkspaceChangeKind(scope.Kind), OwnerID: scope.OwnerID, Trees: api.Trees{"project": {Ref: "initial"}}}
	if err := db.Create(&base).Error; err != nil {
		t.Fatal(err)
	}
	shared, _, err := store.Put(ctx, strings.NewReader("initial\n"), filestore.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	service := New(db, 0, testOwners(db))
	fixture := new(reviewGitFixture)
	var refs [][]string
	for _, value := range []string{"change-one", "change-two", "change-three"} {
		fixture.after = sandbox.WorkspaceTree{Ref: value}
		snapshot, err := service.record(ctx, fixture, scope)
		if err != nil {
			t.Fatal(err)
		}
		current := make([]string, 4)
		if err := db.Model(&changesstore.WorkspaceChangeSnapshot{}).Select("repos").Where("id = ?", snapshot.ID).Row().Scan(&current[0]); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&changesstore.WorkspaceChangeContent{}).Select([]string{"patch", "before", "after"}).
			Where("snapshot_id = ?", snapshot.ID).Row().Scan(&current[1], &current[2], &current[3]); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, current)
	}
	if refs[0][2] == refs[1][2] || refs[0][2] == shared {
		t.Fatal("snapshot bodies share a namespace")
	}
	assertRef := func(ref string, exists bool) {
		t.Helper()
		data, err := store.Read(ctx, ref)
		if (exists && (err != nil || len(data) == 0)) || (!exists && !errors.Is(err, os.ErrNotExist)) {
			t.Fatalf("archive object exists=%v, want %v (%v)", err == nil, exists, err)
		}
	}
	if err := service.collectArchives(ctx); err != nil {
		t.Fatal(err)
	}
	for i, group := range refs {
		for _, ref := range group {
			assertRef(ref, i > 0)
		}
	}
	assertRef(shared, true)
	stagedID := uuid.NewString()
	stagedCtx, err := service.stageArchive(ctx, stagedID)
	if err != nil {
		t.Fatal(err)
	}
	stagedRef, _, err := store.Put(stagedCtx, strings.NewReader("interrupted write"), filestore.Text)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.collectArchives(ctx); err != nil {
		t.Fatal(err)
	}
	assertRef(stagedRef, true)
	service.abandonArchive(ctx, stagedID)
	if err := service.collectArchives(ctx); err != nil {
		t.Fatal(err)
	}
	assertRef(stagedRef, false)
}

func TestRestartDrainsRetiredWorkflowArchivesBeforeNextTick(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := New(db, 0, testOwners(db))
	// Include more than one batch and an unexpired, in-flight capture.
	rows := make([]changesstore.WorkspaceChangeGarbage, 101)
	for i := range rows {
		rows[i] = changesstore.WorkspaceChangeGarbage{ID: uuid.NewString(), ReadyAt: time.Now().UTC().Add(-time.Minute)}
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	active := uuid.NewString()
	if _, err := svc.stageArchive(t.Context(), active); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); svc.RunCleanup(ctx) }()
	defer func() { cancel(); <-done }()
	for {
		var remaining []changesstore.WorkspaceChangeGarbage
		if err := db.Find(&remaining).Error; err != nil {
			t.Fatal(err)
		}
		if len(remaining) == 1 && remaining[0].ID == active {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("startup cleanup left %d records", len(remaining))
		case <-time.After(10 * time.Millisecond):
		}
	}
}
