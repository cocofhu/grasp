package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

type session struct{ caps *grants.AgentCapabilities }

func (s *session) RequireSession(id, token string) error {
	if id != "fixture-session" || token != "fixture-scope" {
		return errors.New("mcp: token not bound to session")
	}
	return nil
}

func (s *session) ActiveCaps(string) *grants.AgentCapabilities { return s.caps }

func TestProviderContract(t *testing.T) {
	host := &session{caps: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return Bind(host, Inputs{SetPreview: toolregtest.Action(t, grants.ToolSetPreview)})
	})
}

func TestProviderChecksCurrentSessionAndGrants(t *testing.T) {
	host := &session{caps: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}
	in := Inputs{SetPreview: func(context.Context, toolapi.Invocation) (string, bool) {
		t.Fatal("unauthorized registration")
		return "", false
	}}
	call := Bind(host, in)[0].Call
	req := toolapi.Invocation{SessionID: "fixture-session", Token: "other"}
	if text, failed := call(t.Context(), req); !failed || text != "set_preview failed: mcp: token not bound to session" {
		t.Fatalf("wrong session token: %s", text)
	}
	req.Token = "fixture-scope"
	host.caps = nil
	if text, failed := call(t.Context(), req); !failed || !strings.Contains(text, "set_preview is not available") {
		t.Fatalf("revoked grant: %s", text)
	}
}
