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

			verify := func(want string, kind models.SandboxRecoveryKind) {
				t.Helper()
				type item struct {
					ID                string
					IdleReclaimExempt json.RawMessage
					Sandbox           *struct{ RecoveryKind models.SandboxRecoveryKind }
				}
				runResponse := h.do("GET", "/api/runs", nil)
				soloResponse := h.do("GET", "/api/solo/sessions", nil)
				if runResponse.Code != http.StatusOK || soloResponse.Code != http.StatusOK {
					t.Fatalf("list runs: %d %s; list Solo sessions: %d %s",
						runResponse.Code, runResponse.Body, soloResponse.Code, soloResponse.Body)
				}
				var runPage struct{ Items []item }
				if err := json.Unmarshal(runResponse.Body.Bytes(), &runPage); err != nil {
					t.Fatal(err)
				}
				var solo struct{ Sessions []item }
				if err := json.Unmarshal(soloResponse.Body.Bytes(), &solo); err != nil {
					t.Fatal(err)
				}
				if len(runPage.Items) != len(runs) || len(solo.Sessions) != len(sessions) {
					t.Fatalf("list sizes: %d runs, %d Solo sessions", len(runPage.Items), len(solo.Sessions))
				}
				for _, row := range append(runPage.Items, solo.Sessions...) {
					if got := string(row.IdleReclaimExempt); got != want {
						t.Errorf("%s idle reclaim exemption = %q, want %q", row.ID, got, want)
					}
				}
				for _, row := range solo.Sessions {
					if row.ID == "active" && (row.Sandbox == nil || row.Sandbox.RecoveryKind != kind) {
						t.Errorf("Solo sandbox = %+v, want recovery kind %q", row.Sandbox, kind)
					}
				}
			}
			verify("", models.SandboxRecoveryKindUnset)
			if _, err := h.mgr.RecoveryKind(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			verify(strconv.FormatBool(tc.exempt), tc.kind)
		})
	}
}
