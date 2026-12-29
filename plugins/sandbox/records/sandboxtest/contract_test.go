package sandboxtest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

const absentID = 50_000

var epoch = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

func checkResidentCRUD(t *testing.T, store records) {
	older := record.Resident{
		Name: "older", Status: sandboxstate.SandboxStatusRunning,
		CreatedAt: epoch, UpdatedAt: epoch.Add(time.Hour),
		Repos: []reporef.SessionRepo{{RepositoryID: "docs"}},
	}
	insertResident(t, store, &older)
	newer := record.Resident{
		Name: "newer", CreatedAt: epoch.Add(time.Minute), UpdatedAt: epoch.Add(time.Minute),
		Status: sandboxstate.SandboxStatusStopped,
	}
	insertResident(t, store, &newer)
	if older.ID == newer.ID {
		t.Fatalf("both inserted residents have ID %d", older.ID)
	}

	older.Repos[0].RepositoryID = "modified input"
	got := getResident(t, store, older.ID)
	if got.Name != older.Name || got.Status != older.Status ||
		!got.CreatedAt.Equal(older.CreatedAt) || !got.UpdatedAt.Equal(older.UpdatedAt) ||
		len(got.Repos) != 1 || got.Repos[0].RepositoryID != "docs" {
		t.Fatalf("resident read by ID = %+v", got)
	}
	got.Repos[0].RepositoryID = "modified result"
	byName, err := store.ByName(older.Name)
	if err != nil || byName == nil || byName.ID != older.ID || len(byName.Repos) != 1 || byName.Repos[0].RepositoryID != "docs" {
		t.Fatalf("resident read by name = %+v, %v", byName, err)
	}

	for _, invalid := range []record.Resident{
		{Name: "missing-project", ProjectOwner: "alice"},
		{Name: "missing-owner", ProjectID: "unowned"},
		{Name: "duplicate-project", ProjectOwner: "alice", ProjectID: older.ProjectID},
	} {
		if err := store.InsertAdmitted(t.Context(), &invalid); err == nil {
			t.Fatalf("accepted invalid binding for %s", invalid.Name)
		}
	}
	duplicate := record.Resident{Name: older.Name, ProjectID: "duplicate", ProjectOwner: "alice"}
	if err := store.InsertAdmitted(t.Context(), &duplicate); err == nil {
		t.Fatal("duplicate resident name was stored")
	}
	assertList(t, store, "alice", newer.ID, older.ID)
	assertList(t, store, "bob")
	assertList(t, store, "")
	requireOK(t, store.Delete(older.ID))
	requireOK(t, store.Delete(older.ID))
	row, err := store.Get(older.ID)
	if row != nil {
		t.Fatalf("deleted resident was returned: %+v", row)
	}
	requireNotFound(t, err)
	row, err = store.ByName(older.Name)
	if row != nil {
		t.Fatalf("deleted resident was returned by name: %+v", row)
	}
	requireNotFound(t, err)
	assertList(t, store, "alice", newer.ID)
}

func checkStart(t *testing.T, store records) {
	row := record.Resident{
		Name:   "placeholder",
		Status: sandboxstate.SandboxStatusCreating, Error: "earlier attempt",
	}
	insertResident(t, store, &row)
	requireOK(t, store.UpdatePulling(row.ID))
	requireStatus(t, store, row.ID, sandboxstate.SandboxStatusPulling)
	requireOK(t, store.UpdatePulling(row.ID))
	requireStatus(t, store, row.ID, sandboxstate.SandboxStatusPulling)
	requireOK(t, store.UpdateCreating(row.ID))
	requireStatus(t, store, row.ID, sandboxstate.SandboxStatusCreating)

	services := api.ResidentServices{ACP: true, IDE: true}
	now := epoch.Add(time.Hour)
	stored, err := store.CompleteStart(row.ID, row.Name, "running-box", services, "git-binding", now)
	if err != nil || !stored {
		t.Fatalf("CompleteStart = %t, %v", stored, err)
	}
	for _, update := range []func(uint) error{store.UpdatePulling, store.UpdateCreating} {
		requireOK(t, update(row.ID))
		requireOK(t, update(absentID))
	}
	got := getResident(t, store, row.ID)
	if got.Name != "running-box" || got.Status != sandboxstate.SandboxStatusRunning ||
		got.SupportsACP != services.ACP || got.SupportsIDE != services.IDE ||
		got.GitBindingsFingerprint != "git-binding" || got.Error != "" ||
		got.LastActiveAt == nil || !got.LastActiveAt.Equal(now) || got.ModelActiveAt == nil || !got.ModelActiveAt.Equal(now) ||
		!got.UpdatedAt.Equal(now) {
		t.Fatalf("completed resident changed after inapplicable updates: %+v", got)
	}
	_, err = store.ByName(row.Name)
	requireNotFound(t, err)
	stored, err = store.CompleteStart(absentID, "placeholder", "absent", services, "", now)
	if err != nil || stored {
		t.Fatalf("CompleteStart on missing resident = %t, %v", stored, err)
	}
}

func checkCapacityAndRemoval(t *testing.T, store records) {
	const owner = "controller"
	lease := record.WorkspaceLeases{Writer: owner, Until: time.Now().Add(time.Minute)}
	live := record.Resident{Name: "live", Status: sandboxstate.SandboxStatusRunning, WorkspaceLeases: lease}
	idle := record.Resident{Name: "idle", Status: sandboxstate.SandboxStatusStopped, WorkspaceLeases: lease}
	insertResident(t, store, &live)
	insertResident(t, store, &idle)
	for _, row := range []record.Resident{
		{Name: "incomplete-start", Status: sandboxstate.SandboxStatusError, CleanupPending: true},
		{Name: "saving", Status: sandboxstate.SandboxStatusSaving},
	} {
		insertResident(t, store, &row)
	}
	assertOccupied(t, store, 3)

	for _, id := range []uint{live.ID, absentID} {
		err := store.transaction(t.Context(), func(ctx context.Context, tx reservation) error {
			return tx.ReserveRecoveryInTransaction(ctx, id)
		})
		requireReservationMismatch(t, err)
	}
	requireStatus(t, store, live.ID, sandboxstate.SandboxStatusRunning)
	reserve := func(writer string, rollback error) error {
		return store.transaction(t.Context(), func(ctx context.Context, tx reservation) error {
			if _, err := tx.ReservationStatus(ctx, idle.ID, writer); err != nil {
				return err
			}
			if err := tx.ReserveRecoveryInTransaction(ctx, idle.ID); err != nil {
				return err
			}
			return rollback
		})
	}
	if err := reserve("stale", nil); err == nil {
		t.Fatal("former writer reserved capacity")
	}
	abort := errors.New("abort admission")
	if err := reserve(owner, abort); !errors.Is(err, abort) {
		t.Fatalf("reservation rollback: %v", err)
	}
	requireStatus(t, store, idle.ID, sandboxstate.SandboxStatusStopped)
	assertOccupied(t, store, 3)
	requireOK(t, reserve(owner, nil))
	requireStatus(t, store, idle.ID, sandboxstate.SandboxStatusResuming)
	requireReservationMismatch(t, reserve(owner, nil))
	if err := store.ReleaseOwnedRecovery(idle.ID, "stale"); err == nil {
		t.Fatal("former writer released capacity")
	}
	requireStatus(t, store, idle.ID, sandboxstate.SandboxStatusResuming)
	assertOccupied(t, store, 4)
	requireOK(t, store.ReleaseOwnedRecovery(live.ID, owner))
	requireOK(t, store.ReleaseOwnedRecovery(idle.ID, owner))
	requireOK(t, store.ReleaseOwnedRecovery(idle.ID, owner))
	requireStatus(t, store, live.ID, sandboxstate.SandboxStatusRunning)
	requireStatus(t, store, idle.ID, sandboxstate.SandboxStatusStopped)
	assertOccupied(t, store, 3)

	requireOK(t, store.BeginRemoval(live.ID))
	requireOK(t, store.BeginRemoval(live.ID))
	removing := requireStatus(t, store, live.ID, sandboxstate.SandboxStatusDeleting)
	if !removing.CleanupPending {
		t.Fatal("removal did not record cleanup intent")
	}
	assertOccupied(t, store, 3)
	requireOK(t, store.MarkReleased(live.ID))
	released := requireStatus(t, store, live.ID, sandboxstate.SandboxStatusStopped)
	if !released.CleanupPending {
		t.Fatal("provider release cleared cleanup intent")
	}
	assertOccupied(t, store, 2)
	requireOK(t, store.Delete(live.ID))
	assertOccupied(t, store, 2)
}

func checkArchives(t *testing.T, store records) {
	row := record.Resident{Name: "project-box", Status: sandboxstate.SandboxStatusRunning}
	insertResident(t, store, &row)
	requireOK(t, store.SaveArchive(row.Name, "initial"))
	requireOK(t, store.SaveArchive("another-project", "foreign output"))
	requireOK(t, store.SaveArchive(row.Name, "newest"))
	requireOK(t, store.Delete(row.ID))
	content, err := store.ReadArchive(row.Name)
	if err != nil || content != "newest" {
		t.Fatalf("read archive = %q, %v", content, err)
	}
	_, err = store.ReadArchive("absent")
	requireNotFound(t, err)
}

func insertResident(t *testing.T, store records, row *record.Resident) {
	t.Helper()
	row.ProjectID, row.ProjectOwner = row.Name, "alice"
	requireOK(t, store.InsertAdmitted(t.Context(), row))
	if row.ID == 0 || row.CreatedAt.IsZero() || row.UpdatedAt.IsZero() {
		t.Fatalf("stored resident has no identity or timestamps: %+v", row)
	}
}

func getResident(t *testing.T, store records, id uint) *record.Resident {
	t.Helper()
	row, err := store.Get(id)
	if row == nil || err != nil {
		t.Fatalf("Get(%d) = %+v, %v", id, row, err)
	}
	return row
}

func assertList(t *testing.T, store records, owner string, want ...uint) {
	t.Helper()
	rows, err := store.ListOwned(t.Context(), owner)
	requireOK(t, err)
	got := make([]uint, len(rows))
	for i, row := range rows {
		got[i] = row.ID
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ListOwned(%q) IDs = %v, want %v", owner, got, want)
	}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func requireNotFound(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing record error = %v, want ErrRecordNotFound", err)
	}
}

func requireStatus(t *testing.T, store records, id uint, want sandboxstate.SandboxStatus) *record.Resident {
	t.Helper()
	row := getResident(t, store, id)
	if row.Status != want {
		t.Fatalf("resident %d status = %v, want %v", id, row.Status, want)
	}
	return row
}

func assertOccupied(t *testing.T, store records, want int64) {
	t.Helper()
	got, err := store.Occupied()
	if err != nil || got != want {
		t.Fatalf("occupied capacity = %d, %v; want %d", got, err, want)
	}
}

func requireReservationMismatch(t *testing.T, err error) {
	t.Helper()
	if err == nil || err.Error() != "sandbox changed while reserving recovery capacity" {
		t.Fatalf("recovery capacity mismatch error = %v", err)
	}
}
