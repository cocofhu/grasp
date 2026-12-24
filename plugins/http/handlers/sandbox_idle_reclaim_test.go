package handlers_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSharedProjectIdleReclaimSupportBeforeSweep(t *testing.T) {
	for _, tc := range []struct {
		driver gateway.Driver
		kind   sandboxstate.SandboxRecoveryKind
		exempt bool
	}{
		{gateway.DriverDocker, sandboxstate.SandboxRecoveryKindFiles, true},
		{gateway.DriverKubernetes, sandboxstate.SandboxRecoveryKindFiles, true},
		{gateway.DriverE2B, sandboxstate.SandboxRecoveryKindSnapshot, false},
	} {
		t.Run(string(tc.driver), func(t *testing.T) {
			h := newHarness(t)

			h.h.Conversation = sessionapp.Open(sessiontest.Stores(h.db, nil), h.sandboxService(), h.h.Agents, nil)
			h.fg.Driver = tc.driver

			residents := []sandboxschema.Sandbox{
				{Name: sandboxtest.LocalID("project-sandbox"), Status: sandboxstate.SandboxStatusRunning, ProjectID: "notes", ProjectOwner: "admin"},
			}
			if err := h.db.Create(&residents).Error; err != nil {
				t.Fatal(err)
			}
			sessions := []conversationschema.Conversation{
				{ID: "starting", UserID: "admin", ProjectID: "notes", SpaceID: "default", Status: sessionstate.Starting},
				{ID: "active", UserID: "admin", Status: sessionstate.Running, ProjectID: "notes", SpaceID: "default", SandboxID: residents[0].ID},
			}
			if err := h.db.Create(&sessions).Error; err != nil {
				t.Fatal(err)
			}

			assertIdleReclaimLists(t, h, "", sandboxstate.SandboxRecoveryKindUnset)
			if _, err := h.mgr.RecoveryKind(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			assertIdleReclaimLists(t, h, strconv.FormatBool(tc.exempt), tc.kind)
		})
	}
}

func assertIdleReclaimLists(t *testing.T, h *harness, want string, kind sandboxstate.SandboxRecoveryKind) {
	t.Helper()
	type item struct {
		ID                string
		IdleReclaimExempt json.RawMessage
		Sandbox           *struct {
			RecoveryKind sandboxstate.SandboxRecoveryKind
		}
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
