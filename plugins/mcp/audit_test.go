package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	host "github.com/cocofhu/grasp/plugins/mcp/host"
)

type events []auditapi.Record

func (e *events) Record(r auditapi.Record) { *e = append(*e, r) }

type historyReader struct{}

func (historyReader) ReadConversationHistory(context.Context, string, host.ConversationHistoryRequest) (host.ConversationHistoryPage, error) {
	return host.ConversationHistoryPage{Summary: "private body"}, nil
}

func TestAuditRecorderRequired(t *testing.T) {
	if _, err := registry.Register(registry.NewHost(), "mcp", Inputs{}, Register); err == nil {
		t.Fatal("MCP started without an audit recorder")
	}
}

func TestRegisteredMCPAuditsToolCalls(t *testing.T) {
	var audit events
	h := registry.NewHost()
	out, err := registry.Register(h, "mcp", Inputs{Audit: &audit}, Register)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := out.Host.ServeRPC("active", "test", nil); code != 503 {
		t.Fatalf("incomplete catalog HTTP %d", code)
	}
	if err := out.Host.InstallTools(out.Host.ToolInputs()); err != nil {
		t.Fatal(err)
	}
	if err := out.Host.InstallTools(out.Host.ToolInputs()); err == nil {
		t.Fatal("installed tools twice")
	}
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Stop(t.Context()); err != nil {
			t.Error(err)
		}
	})
	out.Host.AddScopeSource(func(session string) (string, bool, bool) { return "test", true, session == "active" })
	out.Host.SetActiveSession("active", &grants.AgentCapabilities{Tools: []string{"get_history"}})
	out.Host.SetConversationHistoryProvider(historyReader{})
	call := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history"}}`)
	if _, response := out.Host.ServeRPC("active", "test", call); !strings.Contains(string(response), "private body") {
		t.Fatalf("history response: %s", response)
	}
	out.Host.ServeRPC("active", "wrong", call)
	if len(audit) != 2 || audit[0].Outcome != "ok" || audit[1].Outcome != "fail" {
		t.Fatalf("outcomes: %+v", audit)
	}
	rec := audit[0]
	if rec.Actor != auditapi.SystemActor() || rec.SessionID != "active" || rec.ResourceID != "get_history" || rec.Action != auditapi.AuditActionMCPCall || rec.Summary != "read session history" {
		t.Fatalf("unexpected event: %+v", rec)
	}
	if result, ok := rec.Payload["result"].(string); !ok || !strings.Contains(result, "body omitted") || strings.Contains(result, "private body") {
		t.Fatalf("history leaked to audit: %v", rec.Payload)
	}
}

func TestAuditBoundsToolResult(t *testing.T) {
	var audit events
	auditHook(&audit)("active", "tool", nil, strings.Repeat("a", 2001), false)
	if result := audit[0].Payload["result"]; result != strings.Repeat("a", 2000)+"…" {
		t.Fatalf("unexpected audit payload size: %v", result)
	}
}

func TestConnectOwnsAuthoritativeSessionSource(t *testing.T) {
	var audit events
	out, err := registry.Register(registry.NewHost(), "mcp", Inputs{Audit: &audit}, Register)
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Connect(Bindings{}); err == nil {
		t.Fatal("connected without session source")
	}
	caps := &grants.AgentCapabilities{Tools: []string{"get_history"}}
	active := true
	source := func(id string) (*grants.AgentCapabilities, bool) { return caps, active && id == "bound" }
	if err := out.Connect(Bindings{SessionSource: source}); err != nil {
		t.Fatal(err)
	}
	if got := out.Host.ActiveCaps("bound"); got != caps {
		t.Fatal("missing grant from connected session source")
	}
	if err := out.Connect(Bindings{SessionSource: func(string) (*grants.AgentCapabilities, bool) { return caps, true }}); err == nil {
		t.Fatal("replaced session source")
	}
	active = false
	out.Host.SetActiveSession("bound", caps)
	if out.Host.ActiveCaps("bound") != nil {
		t.Fatal("revoked grant remained active")
	}
}
