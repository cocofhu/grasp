package handlers_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestRunAndSoloIdleReclaimSupportBeforeSweep(t *testing.T) {
	for _, tc := range []struct {
		driver sandbox.Driver
		kind   models.SandboxRecoveryKind
		exempt bool
	}{
		{sandbox.DriverDocker, models.SandboxRecoveryKindFiles, true},
		{sandbox.DriverKubernetes, models.SandboxRecoveryKindFiles, true},
		{sandbox.DriverE2B, models.SandboxRecoveryKindSnapshot, false},
	} {
		t.Run(string(tc.driver), func(t *testing.T) {
			h := newHarness(t)
			h.engine().Halt()
			h.h.Solo = solosession.NewSoloService(h.db, h.sandboxService(), h.h.Agents, nil)
			h.fg.Driver = tc.driver

			runs := []models.Run{
				{ID: "queued", Status: models.RunStatusQueued},
				{ID: "creating", Status: models.RunStatusRunning},
				{ID: "active", Status: models.RunStatusWaitingHuman},
			}
			if err := h.db.Create(&runs).Error; err != nil {
				t.Fatal(err)
			}
			residents := []models.Sandbox{
				{Name: sandbox.NewContainerName(), RunID: "creating", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusCreating},
				{Name: "run-sandbox", RunID: "active", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning},
				{Name: "solo-sandbox", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning},
			}
			if err := h.db.Create(&residents).Error; err != nil {
				t.Fatal(err)
			}
			sessions := []models.SoloSession{
				{ID: "starting", UserID: "admin", Status: models.SoloStatusStarting},
				{ID: "active", UserID: "admin", Status: models.SoloStatusRunning, SandboxID: residents[2].ID},
			}
			if err := h.db.Create(&sessions).Error; err != nil {
				t.Fatal(err)
			}

			assertIdleReclaimLists(t, h, "", models.SandboxRecoveryKindUnset)
			if _, err := h.mgr.RecoveryKind(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			assertIdleReclaimLists(t, h, strconv.FormatBool(tc.exempt), tc.kind)
		})
	}
}

func assertIdleReclaimLists(t *testing.T, h *harness, want string, kind models.SandboxRecoveryKind) {
	t.Helper()
	type item struct {
		ID                string
		IdleReclaimExempt json.RawMessage
		Sandbox           *struct{ RecoveryKind models.SandboxRecoveryKind }
	}
	type list struct {
		Items    []item
		Sessions []item
	}
	read := func(path string) list {
		t.Helper()
		response := h.do("GET", path, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", path, response.Code, response.Body)
		}
		var rows list
		if err := json.Unmarshal(response.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	runs := read("/api/runs").Items
	sessions := read("/api/solo/sessions").Sessions
	if len(runs) != 3 || len(sessions) != 2 {
		t.Fatalf("list sizes: %d runs, %d Solo sessions", len(runs), len(sessions))
	}
	for _, row := range append(runs, sessions...) {
		if got := string(row.IdleReclaimExempt); got != want {
			t.Errorf("%s idle reclaim exemption = %q, want %q", row.ID, got, want)
		}
	}
	for _, row := range sessions {
		if row.ID == "active" && (row.Sandbox == nil || row.Sandbox.RecoveryKind != kind) {
			t.Errorf("Solo sandbox = %+v, want recovery kind %q", row.Sandbox, kind)
		}
	}
}
