package handlers_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestSharedProjectIdleReclaimSupportBeforeSweep(t *testing.T) {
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

			h.h.Conversation = sessionapp.NewConversationService(h.db, h.sandboxService(), h.h.Agents, nil)
			h.fg.Driver = tc.driver

			residents := []models.Sandbox{
				{Name: sandboxtest.LocalID("project-sandbox"), Status: models.SandboxStatusRunning, ProjectID: new("notes"), ProjectOwner: "admin"},
			}
			if err := h.db.Create(&residents).Error; err != nil {
				t.Fatal(err)
			}
			sessions := []models.Conversation{
				{ID: "starting", UserID: "admin", ProjectID: "notes", SpaceID: "default", Status: models.ConversationStatusStarting},
				{ID: "active", UserID: "admin", Status: models.ConversationStatusRunning, ProjectID: "notes", SpaceID: "default", SandboxID: residents[0].ID},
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
	sessions := read("/api/conversations").Sessions
	if len(sessions) != 2 {
		t.Fatalf("session count=%d", len(sessions))
	}
	for _, row := range sessions {
		if got := string(row.IdleReclaimExempt); got != want {
			t.Errorf("%s idle reclaim exemption = %q, want %q", row.ID, got, want)
		}
	}
	for _, row := range sessions {
		if row.ID == "active" && (row.Sandbox == nil || row.Sandbox.RecoveryKind != kind) {
			t.Errorf("Conversation sandbox = %+v, want recovery kind %q", row.Sandbox, kind)
		}
	}
}
