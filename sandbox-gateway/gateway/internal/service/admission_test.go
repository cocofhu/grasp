package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
)

type admissionCounter struct {
	driver.Driver
	calls, destroys atomic.Int32
}

func (d *admissionCounter) Create(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	d.calls.Add(1)
	return d.Driver.Create(ctx, spec)
}

func (d *admissionCounter) Destroy(ctx context.Context, id string) error {
	d.destroys.Add(1)
	return d.Driver.Destroy(ctx, id)
}

func admittedSandbox(t *testing.T, req CreateRequest) (*SandboxService, *admissionCounter, *gorm.DB, *models.Sandbox) {
	t.Helper()
	s, base, db := provisioningService(t)
	d := &admissionCounter{Driver: base}
	s.drv = d
	sb, err := s.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if sb.ReservationKey == nil || d.calls.Load() != 1 {
		t.Fatal("expected one provisioned reservation")
	}
	return s, d, db, sb
}

func TestDelayedDuplicateAfterDestroy(t *testing.T) {
	ctx := t.Context()
	req := CreateRequest{Labels: map[string]string{"grasp.managed": "owner", "grasp.name": "attempt"}}
	s, d, db, sb := admittedSandbox(t, req)
	peer := New(d, store.New(db), s.cfg)

	// B holds a transaction open before its lock, so A must retire the
	// sandbox on another connection. Count both uses of the saved lock key.
	entered := make(chan struct{})
	release, resume := context.WithCancel(ctx)
	defer resume()
	var locks atomic.Int32
	if err := db.Callback().Raw().Before("gorm:raw").Register("test:delay-admission", func(tx *gorm.DB) {
		stmt := tx.Statement
		if !strings.Contains(stmt.SQL.String(), "pg_advisory_xact_lock") || len(stmt.Vars) != 1 || stmt.Vars[0] != *sb.ReservationKey {
			return
		}
		if locks.Add(1) == 1 {
			close(entered)
			select {
			case <-release.Done():
			case <-stmt.Context.Done():
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := peer.Create(ctx, req); result <- err }()
	select {
	case <-entered:
	case err := <-result:
		t.Fatal("duplicate bypassed the reservation lock", err)
	}
	if err := s.Destroy(ctx, sb.ID); err != nil {
		t.Fatal(err)
	}
	resume()
	err := <-result
	if drainErr := peer.Drain(ctx); drainErr != nil {
		t.Fatal(drainErr)
	}
	if !errors.Is(err, store.ErrClosedReservation) || locks.Load() != 2 || d.calls.Load() != 1 || d.destroys.Load() != 1 {
		t.Fatalf("duplicate=%v locks=%d creates=%d destroys=%d", err, locks.Load(), d.calls.Load(), d.destroys.Load())
	}
	if rows, err := peer.List(ListFilter{}); err != nil || len(rows) != 0 {
		t.Fatalf("remaining sandboxes=%d err=%v", len(rows), err)
	}
}

func TestFailedDeletionRollsBackClosure(t *testing.T) {
	const skipWrite = "CREATE FUNCTION skip_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$"
	for _, tc := range []struct {
		name    string
		install []string
		remove  string
	}{
		{
			"closure rejected after delete",
			[]string{"ALTER TABLE gateway_state ADD CONSTRAINT deny_close CHECK (name NOT LIKE 'closed/%')"},
			"ALTER TABLE gateway_state DROP CONSTRAINT deny_close",
		},
		{
			"delete rejected at commit",
			[]string{
				"CREATE TABLE held AS SELECT id FROM sandboxes",
				"ALTER TABLE held ADD FOREIGN KEY (id) REFERENCES sandboxes(id) DEFERRABLE INITIALLY DEFERRED",
			},
			"DROP TABLE held",
		},
		{
			"delete silently skipped",
			[]string{skipWrite, "CREATE TRIGGER skip BEFORE DELETE ON sandboxes FOR EACH ROW EXECUTE FUNCTION skip_write()"},
			"DROP TRIGGER skip ON sandboxes",
		},
		{
			"closure silently skipped",
			[]string{skipWrite, "CREATE TRIGGER skip BEFORE INSERT ON gateway_state FOR EACH ROW EXECUTE FUNCTION skip_write()"},
			"DROP TRIGGER skip ON gateway_state",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			req := CreateRequest{Labels: map[string]string{"grasp.managed": "owner", "grasp.name": "attempt"}}
			s, d, db, sb := admittedSandbox(t, req)
			for _, sql := range tc.install {
				if err := db.Exec(sql).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Destroy(ctx, sb.ID); err == nil {
				t.Fatal("uncommitted deletion reported success")
			}
			assertPendingRetirement(t, s, db, sb, req)
			if err := db.Exec(tc.remove).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.Destroy(ctx, sb.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(sb.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatal("retry retained the sandbox", err)
			}
			if _, err := s.Create(ctx, req); !errors.Is(err, store.ErrClosedReservation) {
				t.Fatal("retry failed to retire the reservation", err)
			}
			if d.calls.Load() != 1 || d.destroys.Load() != 2 {
				t.Fatalf("creates=%d destroys=%d", d.calls.Load(), d.destroys.Load())
			}
		})
	}
}

func assertPendingRetirement(t *testing.T, s *SandboxService, db *gorm.DB, sb *models.Sandbox, req CreateRequest) {
	t.Helper()
	got, err := s.Get(sb.ID)
	if err != nil || got.Status != models.StatusDeleting || got.ReservationKey == nil || *got.ReservationKey != *sb.ReservationKey {
		t.Fatal("lost pending deletion", err)
	}
	var closed bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM gateway_state WHERE name = ?)", *sb.ReservationKey).Scan(&closed).Error; err != nil || closed {
		t.Fatalf("closure survived rollback: closed=%v err=%v", closed, err)
	}
	if _, err := s.Create(t.Context(), req); !errors.Is(err, store.ErrDuplicateReservation) {
		t.Fatal("pending deletion lost its reservation", err)
	}
}

func TestDuplicateReservationAcrossReplicas(t *testing.T) {
	ctx := t.Context()
	s, base := sharedService(t)
	d := &admissionCounter{Driver: base}
	s.drv = d
	peer := New(d, replicaStore(t), s.cfg)
	req := CreateRequest{Labels: map[string]string{"grasp.managed": "owner", "grasp.name": "one-attempt", "extra": "present"}}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, owner := range []*SandboxService{s, peer} {
		go func() {
			<-start
			_, err := owner.Create(ctx, req)
			results <- err
		}()
	}
	close(start)
	accepted := 0
	for range 2 {
		if err := <-results; err == nil {
			accepted++
		} else if !errors.Is(err, store.ErrDuplicateReservation) {
			t.Error("unexpected admission failure", err)
		}
	}
	for _, owner := range []*SandboxService{s, peer} {
		if err := owner.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := peer.List(ListFilter{Labels: req.Labels})
	if err != nil || len(rows) != 1 || accepted != 1 || d.calls.Load() != 1 {
		t.Fatalf("accepted=%d rows=%d creates=%d err=%v", accepted, len(rows), d.calls.Load(), err)
	}
	if closed, err := s.CloseReservation(ctx, "owner", "one-attempt"); err != nil || closed {
		t.Fatal("accepted guest became unavailable to reconciliation", err)
	}
}

func TestCanceledCreateDoesNotOutliveAdmission(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	for i := range 8 {
		guard, err := s.acquire(ctx, fmt.Sprintf("busy-%d", i), true)
		if err != nil {
			t.Fatal(err)
		}
		defer guard.Release()
	}
	request, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Create(request, CreateRequest{}); result <- err }()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("create ignored request deadline", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled create still queued for a lifecycle slot")
	}
	if rows, err := s.List(ListFilter{}); err != nil || len(rows) != 0 || d.LastCreate() != nil {
		t.Fatal("cancelled request was admitted", err)
	}
}

func TestCommittedCreateSurvivesRequestCancel(t *testing.T) {
	s, _, db := provisioningService(t)
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := db.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("test:lost-create-reply", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*models.Sandbox); ok && tx.Error == nil {
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}
	sb, err := s.Create(request, CreateRequest{})
	if err != nil || request.Err() == nil {
		t.Fatal("lost acceptance", err)
	}
	waitSvcRunning(t, s, sb.ID)
}

func TestSharedReservationHasOneOutcome(t *testing.T) {
	s, d := sharedService(t)
	peer := New(d, s.store, s.cfg)
	ctx := t.Context()
	for i := range 10 {
		name := fmt.Sprintf("allocation-%d", i)
		req := CreateRequest{Labels: map[string]string{"grasp.managed": "owner", "grasp.name": name}}
		start := make(chan struct{})
		result := make(chan error, 1)
		go func() { <-start; _, err := s.Create(ctx, req); result <- err }()
		close(start)
		closed, err := peer.CloseReservation(ctx, "owner", name)
		admission := <-result
		if err != nil || (closed && !errors.Is(admission, store.ErrClosedReservation)) || (!closed && admission != nil) {
			t.Fatalf("close and admission disagreed: closed=%t err=%v admission=%v", closed, err, admission)
		}
		rows, err := peer.List(ListFilter{Labels: req.Labels})
		if err != nil || (len(rows) == 0) != closed {
			t.Fatalf("closed=%t records=%d err=%v", closed, len(rows), err)
		}
		// Either arrival order must reject a replay once the guest is gone.
		if !closed {
			if err := peer.Destroy(ctx, rows[0].ID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := peer.Create(ctx, req); !errors.Is(err, store.ErrClosedReservation) {
			t.Fatalf("replay after closed=%t: %v", closed, err)
		}
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}
