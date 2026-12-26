package store

import (
	"context"
	"errors"
	"testing"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/models"
)

func TestReservationAdmissionAndRetirement(t *testing.T) {
	for _, mode := range []string{"plain", "shared"} {
		t.Run(mode, func(t *testing.T) {
			s := testStore(t)
			db, err := s.db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if mode == "shared" {
				s.C, err = cluster.NewJournal(db, t.Name(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx := t.Context()
			closed := func(owner, name string, want bool) {
				t.Helper()
				if got, err := s.CloseReservation(ctx, owner, name); err != nil || got != want {
					t.Fatalf("closed=%v, want %v: %v", got, want, err)
				}
			}
			guest := &models.Sandbox{ID: "accepted", Status: models.StatusCreating}
			guest.SetLabels(map[string]string{managedLabel: "one", reservationLabel: "attempt", "extra": "x"})
			if err := s.Create(ctx, guest); err != nil {
				t.Fatal(err)
			}
			duplicate := &models.Sandbox{ID: "duplicate", Status: models.StatusCreating}
			duplicate.SetLabels(map[string]string{managedLabel: "one", reservationLabel: "attempt", "extra": "y"})
			if err := s.Create(ctx, duplicate); !errors.Is(err, ErrDuplicateReservation) {
				t.Fatal("accepted another guest with different extra labels", err)
			}
			closed("one", "attempt", false)
			closed("two", "attempt", true)
			closed("one", "other", true)
			if err := s.FinishRuntimeRecovery(ctx, guest, models.StatusRunning, ""); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishRuntimeRecovery(ctx, guest, models.StatusError, "late"); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Get(ctx, guest.ID); err != nil || got.Status != models.StatusRunning {
				t.Fatal("stale observation changed guest", err)
			}
			if err := s.Delete(ctx, guest.ID); err != nil {
				t.Fatal(err)
			}
			closed("one", "attempt", true)
			closed("one", "attempt", true)
			peer := New(s.db)
			peer.C = s.C
			if err := peer.Create(ctx, guest); !errors.Is(err, ErrClosedReservation) {
				t.Fatal("reopened reservation after restart", err)
			}
		})
	}
}

func TestReservationFailureIsNotConfirmation(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	if ok, err := s.CloseReservation(ctx, "", "missing"); ok || err == nil {
		t.Fatal("unscoped close", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if ok, err := s.CloseReservation(cancelled, "owner", "pending"); ok || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled close", err)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	// Fail the write after a successful absence check in this test schema.
	if err := s.db.Exec("ALTER TABLE gateway_state ADD CONSTRAINT deny_close CHECK (name NOT LIKE 'closed/%')").Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CloseReservation(ctx, "owner", "pending"); ok || err == nil {
		t.Fatal("failed commit released quota", err)
	}
	sb := &models.Sandbox{ID: "accepted"}
	sb.SetLabels(map[string]string{managedLabel: "owner", reservationLabel: "pending"})
	if err := s.Create(ctx, sb); err != nil {
		t.Fatal("rolled back close blocked admission", err)
	}
	if ok, err := s.CloseReservation(ctx, "owner", "pending"); ok || err != nil {
		t.Fatal("accepted guest was hidden", err)
	}
}
