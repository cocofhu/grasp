package sandboxtest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

const absentID = 50_000

var epoch = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

func checkResidentCRUD(t *testing.T, store records) {
	older := record.Resident{
		Name: "older", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning,
		CreatedAt: epoch, UpdatedAt: epoch.Add(time.Hour),
		Repos: []models.SessionRepo{{ProjectID: "docs"}},
	}
	insertResident(t, store, &older)
	newer := record.Resident{
		Name: "newer", CreatedAt: epoch.Add(time.Minute), UpdatedAt: epoch.Add(time.Minute),
		Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusStopped,
	}
	insertResident(t, store, &newer)
	if older.ID == newer.ID {
		t.Fatalf("both inserted residents have ID %d", older.ID)
	}

	older.Repos[0].ProjectID = "modified input"
	got := getResident(t, store, older.ID)
	if got.Name != older.Name || got.Purpose != older.Purpose || got.Status != older.Status ||
		!got.CreatedAt.Equal(older.CreatedAt) || !got.UpdatedAt.Equal(older.UpdatedAt) ||
		len(got.Repos) != 1 || got.Repos[0].ProjectID != "docs" {
		t.Fatalf("resident read by ID = %+v", got)
	}
	got.Repos[0].ProjectID = "modified result"
	byName, err := store.ByName(older.Name)
	if err != nil || byName == nil || byName.ID != older.ID || len(byName.Repos) != 1 || byName.Repos[0].ProjectID != "docs" {
		t.Fatalf("resident read by name = %+v, %v", byName, err)
	}

	duplicate := record.Resident{Name: older.Name}
	if err := store.InsertAdmitted(t.Context(), &duplicate); err == nil {
		t.Fatal("duplicate resident name was stored")
	}
	assertList(t, store, newer.ID, older.ID)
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
	assertList(t, store, newer.ID)
}

func checkRunNodeSelection(t *testing.T, store records) {
	const run = "run-a"
	for _, seed := range []struct {
		name, run, node string
		purpose         models.SandboxPurpose
		shared          bool
		rank            int
	}{
		{"first-shared", run, "first", models.SandboxPurposeRun, true, 5},
		{"old-node", run, "node", models.SandboxPurposeRun, false, 1},
		{"new-node", run, "node", models.SandboxPurposeRun, false, 3},
		{"latest-shared", run, "last", models.SandboxPurposeRun, true, 8},
		{"solo-node", run, "solo", models.SandboxPurposeSolo, false, 12},
		{"other-run", "run-b", "node", models.SandboxPurposeRun, false, 15},
		{"without-a-run", "", "last", models.SandboxPurposeRun, true, 10},
	} {
		row := record.Resident{
			Name: seed.name, RunID: seed.run, NodeID: seed.node, Shared: seed.shared,
			Purpose: seed.purpose, Status: models.SandboxStatusRunning,
			UpdatedAt: epoch.Add(time.Duration(seed.rank) * time.Minute),
		}
		insertResident(t, store, &row)
	}

	for _, want := range []struct{ run, node, name string }{
		{run, "node", "new-node"},
		{run, "missing", "latest-shared"},
		{run, "solo", "latest-shared"},
		{"run-b", "node", "other-run"},
	} {
		got, err := store.RunNode(want.run, want.node)
		if err != nil || got.Name != want.name || got.Purpose != models.SandboxPurposeRun {
			t.Errorf("RunNode(%q, %q) = %+v, %v; want %q", want.run, want.node, got, err, want.name)
		}
	}
	for _, runID := range []string{"run-b", "missing", ""} {
		row, err := store.RunNode(runID, "unknown")
		if row.ID != 0 {
			t.Errorf("unmatched RunNode(%q) returned %+v", runID, row)
		}
		requireNotFound(t, err)
	}
}

func checkStart(t *testing.T, store records) {
	row := record.Resident{
		Name: "placeholder", Purpose: models.SandboxPurposeRun,
		Status: models.SandboxStatusCreating, Error: "earlier attempt",
	}
	insertResident(t, store, &row)
	requireOK(t, store.UpdatePulling(row.ID))
	requireStatus(t, store, row.ID, models.SandboxStatusPulling)
	requireOK(t, store.UpdatePulling(row.ID))
	requireStatus(t, store, row.ID, models.SandboxStatusPulling)
	requireOK(t, store.UpdateCreating(row.ID))
	requireStatus(t, store, row.ID, models.SandboxStatusCreating)

	endpoint := api.ResidentEndpoint{Host: "sandbox.test", ACPPort: 5555, CodeServerPort: 4200}
	now := epoch.Add(time.Hour)
	stored, err := store.CompleteStart(row.ID, "running-box", "/sandbox-home", endpoint, "model-binding", "git-binding", now)
	if err != nil || !stored {
		t.Fatalf("CompleteStart = %t, %v", stored, err)
	}
	for _, update := range []func(uint) error{store.UpdatePulling, store.UpdateCreating} {
		requireOK(t, update(row.ID))
		requireOK(t, update(absentID))
	}
	got := getResident(t, store, row.ID)
	if got.Name != "running-box" || got.HomeDir != "/sandbox-home" || got.Status != models.SandboxStatusRunning ||
		got.Host != endpoint.Host || got.ACPPort != endpoint.ACPPort || got.CodeServerPort != endpoint.CodeServerPort ||
		got.ModelBindingFingerprint != "model-binding" || got.GitBindingsFingerprint != "git-binding" || got.Error != "" ||
		got.LastActiveAt == nil || !got.LastActiveAt.Equal(now) || got.ModelActiveAt == nil || !got.ModelActiveAt.Equal(now) ||
		!got.UpdatedAt.Equal(now) {
		t.Fatalf("completed resident changed after inapplicable updates: %+v", got)
	}
	_, err = store.ByName(row.Name)
	requireNotFound(t, err)
	stored, err = store.CompleteStart(absentID, "absent", "", endpoint, "", "", now)
	if err != nil || stored {
		t.Fatalf("CompleteStart on missing resident = %t, %v", stored, err)
	}
}

func checkCapacityAndRemoval(t *testing.T, store records) {
	live := record.Resident{Name: "live", Status: models.SandboxStatusRunning}
	idle := record.Resident{Name: "idle", Status: models.SandboxStatusStopped}
	insertResident(t, store, &live)
	insertResident(t, store, &idle)
	for _, row := range []record.Resident{
		{Name: "incomplete-start", Status: models.SandboxStatusError, CleanupPending: true},
		{Name: "saving", Status: models.SandboxStatusSaving},
	} {
		insertResident(t, store, &row)
	}
	assertOccupied(t, store, 3)

	for _, id := range []uint{live.ID, absentID} {
		requireReservationMismatch(t, store.ReserveRecovery(id))
	}
	requireStatus(t, store, live.ID, models.SandboxStatusRunning)
	requireOK(t, store.ReserveRecovery(idle.ID))
	requireStatus(t, store, idle.ID, models.SandboxStatusResuming)
	requireReservationMismatch(t, store.ReserveRecovery(idle.ID))
	assertOccupied(t, store, 4)
	requireOK(t, store.ReleaseRecovery(live.ID))
	requireOK(t, store.ReleaseRecovery(idle.ID))
	requireOK(t, store.ReleaseRecovery(idle.ID))
	requireStatus(t, store, live.ID, models.SandboxStatusRunning)
	requireStatus(t, store, idle.ID, models.SandboxStatusStopped)
	assertOccupied(t, store, 3)

	requireOK(t, store.BeginRemoval(live.ID))
	requireOK(t, store.BeginRemoval(live.ID))
	removing := requireStatus(t, store, live.ID, models.SandboxStatusDeleting)
	if !removing.CleanupPending {
		t.Fatal("removal did not record cleanup intent")
	}
	assertOccupied(t, store, 3)
	requireOK(t, store.MarkReleased(live.ID))
	released := requireStatus(t, store, live.ID, models.SandboxStatusStopped)
	if !released.CleanupPending {
		t.Fatal("provider release cleared cleanup intent")
	}
	assertOccupied(t, store, 2)
	requireOK(t, store.Delete(live.ID))
	assertOccupied(t, store, 2)
}

func checkArchives(t *testing.T, store records) {
	const run = "archive-run"
	shared := record.Resident{Name: "shared", RunID: run, NodeID: "z", Profile: "shared-agent", Shared: true}
	dedicated := record.Resident{Name: "dedicated", RunID: run, NodeID: "a", Profile: "dedicated-agent"}
	otherRun := record.Resident{Name: "foreign", RunID: "foreign", NodeID: "unknown", Profile: "foreign-agent"}
	for _, resident := range []*record.Resident{&shared, &dedicated, &otherRun} {
		insertResident(t, store, resident)
	}
	content, err := store.ReadArchive(shared.Name)
	if content != "" {
		t.Fatalf("missing archive returned %q", content)
	}
	requireNotFound(t, err)
	requireOK(t, store.SaveArchive(shared.Name, "shared output"))
	requireOK(t, store.SaveArchive(dedicated.Name, "initial output"))
	requireOK(t, store.SaveArchive(otherRun.Name, "foreign output"))
	initial := store.RunArchives(run)
	if len(initial) != 2 || initial[0].Name != dedicated.Name || initial[1].Name != shared.Name ||
		initial[0].RunID != run || initial[0].NodeID != dedicated.NodeID || initial[0].Profile != dedicated.Profile ||
		initial[0].ID == 0 || initial[0].CreatedAt.IsZero() {
		t.Fatalf("ordered and attributed archives = %+v", initial)
	}
	requireOK(t, store.SaveArchive(dedicated.Name, "replacement output"))
	replaced := store.RunArchives(run)
	if len(replaced) != 2 || replaced[0].ID != initial[0].ID || !replaced[0].CreatedAt.Equal(initial[0].CreatedAt) ||
		replaced[0].Content != "replacement output" {
		t.Fatalf("archive replacement = %+v", replaced)
	}

	requireOK(t, store.Delete(dedicated.ID))
	requireOK(t, store.Delete(shared.ID))
	content, err = store.ReadArchive(dedicated.Name)
	if err != nil || content != "replacement output" {
		t.Fatalf("archive after resident deletion = %q, %v", content, err)
	}
	for _, want := range []struct{ node, content string }{
		{dedicated.NodeID, "replacement output"},
		{"unknown", "shared output"},
	} {
		content, err := store.ReadNodeArchive(run, want.node, shared)
		if err != nil || content != want.content {
			t.Errorf("ReadNodeArchive(%q) = %q, %v; want %q", want.node, content, err, want.content)
		}
	}
	content, err = store.ReadNodeArchive(run, "unknown", dedicated)
	if content != "" {
		t.Fatalf("non-shared resident fell back to %q", content)
	}
	requireNotFound(t, err)
}

func insertResident(t *testing.T, store records, row *record.Resident) {
	t.Helper()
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

func assertList(t *testing.T, store records, want ...uint) {
	t.Helper()
	rows, err := store.List()
	requireOK(t, err)
	got := make([]uint, len(rows))
	for i, row := range rows {
		got[i] = row.ID
	}
	if !slices.Equal(got, want) {
		t.Fatalf("List IDs = %v, want %v", got, want)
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

func requireStatus(t *testing.T, store records, id uint, want models.SandboxStatus) *record.Resident {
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
