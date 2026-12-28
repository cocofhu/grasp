package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// Only the empty directory checkout and Agent process run outside the installation.
type emptyCheckout struct{ worktree.Client }

func (emptyCheckout) PrepareWorktree(context.Context, worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	return worktree.CheckoutResult{}, nil
}

type handoffResident struct {
	*resident.Service
	chat *sandboxtest.RestoreChat
}

// The fake gateway has a running resident but no ACP bridge to wake.
func (*handoffResident) Wake(context.Context, uint) error { return nil }

func (*handoffResident) BindChat(context.Context, conversationapi.ChatBinding, agentapi.Agent, string) (map[string]string, error) {
	return nil, nil
}

func (r *handoffResident) RunChat(ctx context.Context, row conversationapi.ChatBinding, prompt string, images []blob.PromptImage, execution *message.ChatExecution, event func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	return r.chat.ChatWithTimeout(ctx, row.SandboxID, prompt, images, 0, execution, event)
}

func seedHandoffAgents(t *testing.T, core *installationServices) {
	t.Helper()
	key, err := core.Agent.Credentials.Create(credentialapi.CredentialInput{
		Purpose: envauth.CredentialPurposeToolAuth, ToolID: "cursor", Name: "fixture", Value: "test-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.Agent.ModelConfigurations.Create(modelrouting.Configuration{
		Name: "Fixture", Backend: clicatalog.BackendCursor,
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: key.ID, ModelID: "auto"},
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := agentapi.Agent{Name: "unconfigured", AcpBackend: clicatalog.BackendCursor}
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	agent.Name, agent.ModelBinding = "reviewer", modelrouting.ConfigurationReference(cfg.ID)
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	agent.Name = "author"
	agent.Capabilities = &grants.AgentCapabilities{Tools: []string{grants.ToolCreateSession, grants.ToolSendMessage}}
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
}

func openHandoffProject(t *testing.T, core *installationServices, chat *sandboxtest.RestoreChat) (*projectServices, *conversationapi.Session) {
	t.Helper()
	fg := sandboxtest.New(t)
	residents := &handoffResident{Service: core.Sandbox.OpenResidents(fg.Client(), sandboxtest.InstallationID), chat: chat}
	workspaces := core.Projects.Service.Open(func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return emptyCheckout{}, func() {}, nil
	})
	t.Cleanup(workspaces.Stop)
	sessions, err := core.AgentLoop.Project.Open(workspaces, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	db := core.Storage.DB
	authtest.SeedAccount(t, db, "alice", "fixture", false)
	seedHandoffAgents(t, core)
	project, err := workspaces.CreateProject(t.Context(), "alice", projectapi.ProjectInput{Name: "demo", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("handoff"), ProjectID: project.ID, ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	fg.Seed(sb.Name)
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	v, err := sessions.Create(t.Context(), "alice", opsapi.CreateInput{ProjectID: project.ID, RequestID: "source", AgentName: "author"})
	if err != nil {
		t.Fatal(err)
	}
	source, err := sessions.Load(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &projectServices{service: workspaces, sessions: sessions}, source
}

type workspaceReceipt struct{ SessionID, MessageID, ClientMessageID, Status string }

func checkHandoffCounts(t *testing.T, core *installationServices, project *projectServices, spaces int, sessions int64) {
	t.Helper()
	rows, err := project.service.List(t.Context(), "alice")
	if err != nil || len(rows) != 1 || len(rows[0].Spaces) != spaces {
		t.Fatalf("workspaces: %+v, %v", rows, err)
	}
	for _, model := range []any{&conversationschema.Conversation{}, &conversationschema.ConversationCreationKey{}} {
		var n int64
		if err := core.Storage.DB.Model(model).Count(&n).Error; err != nil || n != sessions {
			t.Fatalf("%T: %d, want %d, %v", model, n, sessions, err)
		}
	}
}

func TestCompiledWorkspaceAndHandoff(t *testing.T) {
	credentialtest.SetKey(t)
	cfg, services := openCompiledServices(t)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	chat := sandboxtest.NewRestoreChat(false)
	project, source := openHandoffProject(t, core, chat)
	call := func(token, name string, args map[string]any, deny bool) workspaceReceipt {
		t.Helper()
		text, failed := mcptest.Call(t, core.Mcp.Host, name, toolapi.Invocation{SessionID: source.ID, Token: token, Arguments: args})
		var result workspaceReceipt
		if failed != deny || (!failed && json.Unmarshal([]byte(text), &result) != nil) {
			t.Fatalf("%s: %s, failed=%v", name, text, failed)
		}
		return result
	}
	token := mcptest.Grant(core.Mcp.Host, source.ID)
	// A local diagnostic grant cannot act as the author of a Runner turn.
	for _, name := range []string{"workspace_create", "agent_handoff", "list_handoff_targets", "share_artifact", grants.ToolCreateSession, grants.ToolSendMessage, grants.ToolListSessions, grants.ToolGetMessages} {
		call("wrong", name, nil, true)
		call(token, name, map[string]any{"requestId": "job", "agentName": "reviewer"}, true)
	}
	checkHandoffCounts(t, core, project, 1, 1)
	if len(chat.Seen()) != 0 {
		t.Fatal("diagnostics created work")
	}
}
