package store

import (
	"context"
	"errors"
	"maps"
	"testing"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/models"
)

func TestInvalidReservationInputBeforeWrite(t *testing.T) {
	// Leave the database unset so even preparing the store would fail the test.
	s := New(nil)
	for _, tc := range []struct {
		name   string
		labels map[string]string
	}{
		{"unmanaged key", map[string]string{"a\x00b": "value"}},
		{"extra value", map[string]string{managedLabel: "server", reservationLabel: "job", "extra": "a\x00b"}},
		{"installation", map[string]string{managedLabel: "srv\x00", reservationLabel: "job"}},
		{"name", map[string]string{managedLabel: "server", reservationLabel: "\x00job"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sb := &models.Sandbox{}
			sb.SetLabels(tc.labels)
			if err := s.Create(t.Context(), sb); !errors.Is(err, ErrInvalidLabel) {
				t.Fatalf("Create returned %v, want ErrInvalidLabel", err)
			}
			if err := s.Save(t.Context(), sb); !errors.Is(err, ErrInvalidLabel) {
				t.Fatalf("Save returned %v, want ErrInvalidLabel", err)
			}
		})
	}
	for _, tc := range []struct{ owner, name string }{{"srv\x00", "job"}, {"server", "\x00job"}} {
		if closed, err := s.CloseReservation(t.Context(), tc.owner, tc.name); closed || !errors.Is(err, ErrInvalidLabel) {
			t.Fatalf("CloseReservation(%q, %q) = %v, %v", tc.owner, tc.name, closed, err)
		}
	}
}

func TestValidReservationLabels(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels map[string]string
	}{
		{"omitted", nil},
		{"ordinary", map[string]string{managedLabel: "server", reservationLabel: "job", "team": "ops"}},
		{"literal escapes", map[string]string{managedLabel: `srv\u0000`, reservationLabel: `\u0000job`, `a\u0000b`: `x\u0000y`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sb := &models.Sandbox{}
			sb.SetLabels(tc.labels)
			got, err := labelsForWrite(sb)
			if err != nil || !maps.Equal(got, tc.labels) {
				t.Fatalf("decoded labels = %q, %v", got, err)
			}
			if tc.labels != nil {
				if err := validateReservationIdentity(got[managedLabel], got[reservationLabel]); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func reservationTestStore(t *testing.T, encrypted bool) *Store {
	t.Helper()
	s := testStore(t)
	db, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if encrypted {
		s.C, err = cluster.NewJournal(db, t.Name(), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		if err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestReservationAdmissionAndRetirement(t *testing.T) {
	for _, mode := range []string{"plain", "shared"} {
		t.Run(mode, func(t *testing.T) {
			s := reservationTestStore(t, mode == "shared")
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
			assertRetiredOnRestart(t, s, guest)
			closed("one", "attempt", true)
			closed("one", "attempt", true)
		})
	}
}

func assertRetiredOnRestart(t *testing.T, s *Store, guest *models.Sandbox) {
	t.Helper()
	ctx := t.Context()
	peer := New(s.db)
	peer.C = s.C
	// A replay must already fail before any explicit close or retry.
	if err := peer.Create(ctx, guest); !errors.Is(err, ErrClosedReservation) {
		t.Fatal("reopened reservation after restart", err)
	}
	if peer.C != nil {
		if body, _, err := peer.C.Read(ctx, *guest.ReservationKey); err != nil || body != "" {
			t.Fatal("cannot read encrypted retirement marker", err)
		}
	}
	if err := peer.Delete(ctx, guest.ID); err != nil {
		t.Fatal("retry after lost delete reply", err)
	}
}

func reservationSandbox(id, owner, name string) *models.Sandbox {
	sb := &models.Sandbox{ID: id, Status: models.StatusCreating}
	sb.SetLabels(map[string]string{managedLabel: owner, reservationLabel: name})
	return sb
}

func TestReservationIgnoresUnrelatedLabels(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	other := reservationSandbox("other", "other-installation", "job")
	if err := s.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	// Simulate stored text that PostgreSQL cannot cast to jsonb, bypassing input validation.
	other.SetLabels(map[string]string{managedLabel: "other-installation", reservationLabel: "job", "extra": "a\x00b"})
	if err := s.db.Model(other).UpdateColumn("labels", other.LabelsJSON).Error; err != nil {
		t.Fatal(err)
	}

	if err := s.Create(ctx, reservationSandbox("first", "server", "job")); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, reservationSandbox("second", "server", "job")); !errors.Is(err, ErrDuplicateReservation) {
		t.Fatalf("duplicate admission returned %v", err)
	}
	if closed, err := s.CloseReservation(ctx, "server", "job"); err != nil || closed {
		t.Fatalf("occupied reservation: closed=%v err=%v", closed, err)
	}
	if closed, err := s.CloseReservation(ctx, "server", "unused"); err != nil || !closed {
		t.Fatalf("unused reservation: closed=%v err=%v", closed, err)
	}
	if err := s.Create(ctx, reservationSandbox("late", "server", "unused")); !errors.Is(err, ErrClosedReservation) {
		t.Fatalf("late admission returned %v", err)
	}
}

func TestReservationKeyIsUniqueAndStable(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	guest := reservationSandbox("first", "ab", "c")
	if err := s.Create(ctx, guest); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, reservationSandbox("second", "a", "bc")); err != nil {
		t.Fatal("distinct identities with the same concatenation", err)
	}
	// Full-row lifecycle updates must not release the original reservation.
	guest.ReservationKey = nil
	guest.SetLabels(map[string]string{managedLabel: "ab", reservationLabel: "new"})
	if err := s.Save(ctx, guest); err != nil {
		t.Fatal(err)
	}
	saved, err := s.Get(ctx, guest.ID)
	if err != nil || saved.ReservationKey == nil || *saved.ReservationKey == "" {
		t.Fatalf("missing reservation key after save: %v", err)
	}
	// Exercise the unique index independently of the store's admission check.
	result := s.db.Exec("INSERT INTO sandboxes (id, reservation_key) VALUES (?, ?) ON CONFLICT (reservation_key) DO NOTHING",
		"duplicate", *saved.ReservationKey)
	if result.Error != nil || result.RowsAffected != 0 {
		t.Fatalf("duplicate key insert: rows=%d err=%v", result.RowsAffected, result.Error)
	}
	if err := s.Delete(ctx, guest.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, reservationSandbox("late", "ab", "c")); !errors.Is(err, ErrClosedReservation) {
		t.Fatal("delete did not retire the original admission key", err)
	}
	if err := s.Create(ctx, reservationSandbox("replacement", "ab", "new")); err != nil {
		t.Fatal("delete retired the edited labels", err)
	}
}

func TestReservationKeyRequiresBothLabels(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	for _, sb := range []*models.Sandbox{
		{ID: "plain"},
		reservationSandbox("owner-only", "server", ""),
		reservationSandbox("name-only", "", "job"),
	} {
		stale := "unused"
		sb.ReservationKey = &stale
		if err := s.Create(ctx, sb); err != nil {
			t.Fatal(err)
		}
		saved, err := s.Get(ctx, sb.ID)
		if err != nil || saved.ReservationKey != nil {
			t.Fatalf("%s: expected NULL reservation key, err=%v", sb.ID, err)
		}
		if err := s.Delete(ctx, sb.ID); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := s.db.Raw("SELECT count(*) FROM gateway_state WHERE name = '' OR name LIKE 'closed/%'").Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("unreserved deletions left %d markers: %v", count, err)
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
