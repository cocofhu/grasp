package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

type bindingResident struct{ sandboxrecord.Resident }

func (r *bindingResident) Get(id uint) (*sandboxrecord.Resident, error) {
	if id != r.ID {
		return nil, errors.New("missing resident")
	}
	return &r.Resident, nil
}

type bindingAgents map[string]agentapi.Agent

func (a bindingAgents) Get(name string) (agentapi.Agent, bool) {
	agent, ok := a[name]
	return agent, ok
}

func TestSessionBindingLifecycle(t *testing.T) {
	chat := conversationapi.ChatBinding{
		ID: "chat", ChatID: "gateway", ToolToken: "fixture", Running: true,
		AgentName: "reader", ProjectID: "project", UserID: "alice", SandboxID: 7,
	}
	sb := bindingResident{sandboxrecord.Resident{
		ID: chat.SandboxID, Name: "guest", ProjectID: chat.ProjectID, ProjectOwner: chat.UserID, Status: sandboxstate.SandboxStatusRunning,
	}}
	agents := bindingAgents{"reader": {Name: "reader", Capabilities: &grantsapi.AgentCapabilities{Tools: []string{"get_history"}}}}
	var membership error
	b := session.BindingLookup{
		ChatBinding: func(_ context.Context, id string) (conversationapi.ChatBinding, error) {
			if id != chat.ID {
				return conversationapi.ChatBinding{}, errors.New("missing conversation")
			}
			return chat, nil
		},
		Residents: &sb, Agents: agents,
		CheckMembership: func(context.Context, string) error { return membership },
	}
	if _, live, owned := b.Scope("unknown"); live || owned {
		t.Fatal("missing conversation was claimed")
	}
	if token, live, owned := b.Scope(" chat "); !live || !owned || token != chat.ToolToken {
		t.Fatal("valid injected binding rejected")
	}
	if _, guest := b.Allocation(t.Context(), chat.ID, "bob"); guest != nil {
		t.Fatal("returned another user's allocation")
	}
	caps, ok := b.Capabilities(chat.ID)
	if !ok || !caps.HasTool("get_history") {
		t.Fatal("missing current grant")
	}
	caps.Tools[0] = grantsapi.ToolAskForm
	if !agents["reader"].Capabilities.HasTool("get_history") {
		t.Fatal("the caller mutated the stored grants")
	}
	if binding, ok := b.History(t.Context(), chat.ID); !ok || binding.SandboxID != sb.ID || binding.ChatID != chat.ChatID {
		t.Fatal("missing current history binding")
	}
	for _, tc := range []struct {
		name   string
		change func()
	}{
		{"inactive conversation", func() { chat.Running = false }},
		{"changed user", func() { chat.UserID = "bob" }},
		{"revoked membership", func() { membership = errors.New("disabled") }},
		{"changed owner", func() { sb.ProjectOwner = "bob" }},
		{"changed project", func() { sb.ProjectID = "other" }},
		{"no chat", func() { chat.ChatID = "" }},
		{"revoked bearer", func() { chat.ToolToken = "" }},
		{"retiring chat", func() { sb.PendingChatReleases = []string{chat.ChatID} }},
		{"previous allocation", func() { chat.SandboxID++ }},
		{"unnamed guest", func() { sb.Name = " " }},
		{"stopped guest", func() { sb.Status = sandboxstate.SandboxStatusStopped }},
		{"retiring guest", func() { sb.CleanupPending = true }},
		{"missing agent", func() { chat.AgentName = "deleted" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, resident := chat, sb
			defer func() { chat, sb, membership = before, resident, nil }()
			tc.change()
			if token, live, owned := b.Scope(chat.ID); live || !owned || token != "" {
				t.Fatal("inactive conversation retained access or lost its namespace")
			}
			if caps, ok := b.Capabilities(chat.ID); ok || caps != nil {
				t.Fatal("inactive conversation kept its tool grants")
			}
			if _, ok := b.History(t.Context(), chat.ID); ok {
				t.Fatal("inactive conversation kept its history binding")
			}
		})
	}
}
