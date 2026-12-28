package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Two live Chats share one Runner. The CLI, checkout, pool inventory and S3
// backend are fixtures. The installation issues both grants at real dispatch.
func TestIsolatedRunnerHistory(t *testing.T) {
	testRunner(t, "get_history", nil, checkRunnerHistory)
}

func testRunner(t *testing.T, tool string, intercept func(http.Handler) http.Handler, verify func(*testing.T, string, *installationServices, *projectServices)) {
	if os.Getenv("GRASP_RUNNER_NETNS") != "1" {
		t.Skip("requires unshare, ip, curl, socat, GRASP_RUNTIME_BUNDLE and isolated PostgreSQL")
	}
	credentialtest.SetKey(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "exchange"), 0700); err != nil {
		t.Fatal(err)
	}
	ln := runnerAddress(t)
	public := httptest.NewUnstartedServer(nil)
	t.Cleanup(public.Close)
	cfg := runnerConfig(t, root, ln.Addr().String())
	client, launch := prepareRunnerPool(t, root)
	core := openPreviewInstallation(t, cfg)
	project := openRunnerProject(t, core, client)
	runtime := project.httpRuntime(cfg, lifecycle.NewCoordinator(shutdownHTTPTimeout), core.Identity.Service.SSHKeys)
	handler, err := core.Http.Router(runtime)
	if err != nil {
		t.Fatal(err)
	}
	public.Config.Handler = handler
	public.Start()
	ctx, stop := context.WithCancelCause(t.Context())
	defer stop(nil)
	if intercept == nil {
		server := core.serveRunner(ln, stop)
		t.Cleanup(func() { _ = server.Close() })
	} else {
		server := &http.Server{Handler: intercept(core.Http.Routes.Runner(core.Http.Handlers))}
		go func() {
			if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
				stop(err)
			}
		}()
		t.Cleanup(func() { _ = server.Close() })
	}
	(&nodeProcess{url: public.URL}).request(t, "GET", "/api/live", "", "", 200)
	launch(ln.Addr().String(), public.Listener.Addr().String())
	seedRunnerAgent(t, core, tool)
	verify(t, root, core, project)
	if ctx.Err() != nil {
		t.Fatal(context.Cause(ctx))
	}
}

func checkRunnerHistory(t *testing.T, root string, core *installationServices, project *projectServices) {
	ids := createPlatformChats(t, core, project, "left", "right")
	for _, id := range ids {
		seedRunnerHistory(t, root, core, id)
	}
	for _, id := range ids {
		_, err := project.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "read-" + id, Text: "last-" + id})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		verifyRunnerHistory(t, root, project, id)
	}
	sandboxtest.WaitFor(t, "both Workers settled", func() bool { return project.sessions.ActiveCount() == 0 })
	waitRunnerSettled(t, ids...)
}

// ActiveCount reaches zero before the final transaction releases the claim
// and grant. Keep the fixture live until that commit is visible for each Chat.
func waitRunnerSettled(t *testing.T, ids ...string) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), config.GetConfig().Database.DSN)
	if err != nil {
		t.Fatal("local PostgreSQL unavailable")
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, id := range ids {
		waitSettled(t, conn, id)
	}
}

func runnerConfig(t *testing.T, root, addr string) *config.Config {
	t.Helper()
	path := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(path, []byte("server:\n  mcp_listen: "+addr+"\n  mcp_advertise: http://"+addr+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.GetConfig()
	t.Cleanup(func() { config.StoreConfig(previous) })
	t.Setenv("GRASP_DB_DSN", databasetest.PostgresDSN(t))
	if err := config.Load(path); err != nil {
		t.Fatal(err)
	}
	cfg := config.GetConfig()
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)
	return cfg
}

func openRunnerProject(t *testing.T, core *installationServices, client *gateway.GatewayClient) *projectServices {
	t.Helper()
	r := &platformResident{core.Sandbox.OpenResidents(client, sandboxtest.InstallationID)}
	ws := core.Projects.Service.Open(func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return emptyCheckout{}, func() {}, nil
	})
	t.Cleanup(ws.Stop)
	sessions, err := core.AgentLoop.Project.Open(ws, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	project := &projectServices{service: ws, sessions: sessions, sandboxes: r.Service}
	project.preview, project.stopPreview, err = core.Preview.Open(r.Manager())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(project.stopPreview)
	return project
}

func seedRunnerAgent(t *testing.T, core *installationServices, tool string) {
	t.Helper()
	authtest.SeedAccount(t, core.Storage.DB, "alice", "fixture", false)
	access := credentialtest.CodexAccess(1, time.Now().Add(24*time.Hour))
	key, err := core.Agent.Credentials.Create(credentialapi.CredentialInput{
		Purpose: envauth.CredentialPurposeToolAuth, ToolID: "codex", Name: "local",
		Value: credentialtest.CodexLogin(t, access, "synthetic-refresh"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.Agent.ModelConfigurations.Create(modelrouting.Configuration{
		Name: "test", Backend: clicatalog.BackendCodex,
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: key.ID, ModelID: "gpt-5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	selected := []string{tool}
	if tool == grants.ToolCreateSession {
		selected = append(selected, grants.ToolListSessions, grants.ToolGetMessages, grants.ToolSendMessage, "register_artifact", "list_artifacts", "get_artifact")
	}
	if tool == "get_artifact" {
		selected = append(selected, "list_artifacts", "read_reference")
	}
	agent := agentapi.Agent{Name: "author", AcpBackend: clicatalog.BackendCodex,
		ModelBinding: modelrouting.ConfigurationReference(cfg.ID), Capabilities: &grants.AgentCapabilities{Tools: selected}}
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
}

func seedRunnerHistory(t *testing.T, root string, core *installationServices, id string) {
	t.Helper()
	var row conversationschema.Conversation
	db := core.Storage.DB
	if err := db.Where("id = ?", id).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.ChatID == "" || row.ChatID == id || !filepath.IsLocal(row.WorkDir) {
		t.Fatal("invalid Chat fixture")
	}
	if err := os.MkdirAll(runnerGuestDir(root, row.WorkDir), 0700); err != nil {
		t.Fatal(err)
	}
	for _, item := range []conversationschema.ConversationMessage{
		{ID: "first-" + id, Role: message.ConversationMessageRoleUser, Content: "start-" + id},
		{ID: "second-" + id, Role: message.ConversationMessageRoleAssistant, Content: "reply-" + id},
	} {
		item.SessionID, item.ContextID = id, row.ContextID
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func verifyRunnerHistory(t *testing.T, root string, p *projectServices, id string) {
	t.Helper()
	sandboxtest.WaitForWithin(t, "completed stdio history turn", 50*time.Second, func() bool {
		rows, err := p.sessions.Messages(id, "alice")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) < 4 {
			return false
		}
		if rows[3].Error != "" {
			t.Fatalf("turn failed: %s", rows[3].Error)
		}
		return rows[3].Content == "history verified"
	})
	rows, err := p.sessions.Messages(id, "alice")
	if err != nil || len(rows) != 4 || rows[2].Content != "last-"+id {
		t.Fatalf("unexpected transcript length %d: %v", len(rows), err)
	}
	client := p.sandboxes.SessionClient(id)
	if client == nil || client.ChatID() == id {
		t.Fatal("missing distinct Worker")
	}
	data, err := os.ReadFile(filepath.Join(root, "exchange", client.ChatID()))
	if err != nil {
		t.Fatal(err)
	}
	var pages []message.ConversationHistoryPage
	if json.Unmarshal(data, &pages) != nil || len(pages) != 2 {
		t.Fatal("missing history pages")
	}
	a, b := pages[0], pages[1]
	if a.ConversationID != id || b.ConversationID != id || a.HistoryVersion == "" || a.HistoryVersion != b.HistoryVersion ||
		!a.HasMore || a.NextCursor == "" || b.HasMore || b.NextCursor != "" || len(a.Messages) != 2 || len(b.Messages) != 1 {
		t.Fatal("incorrect session, snapshot or pagination")
	}
	for i, got := range append(b.Messages, a.Messages...) {
		want := rows[i]
		if got.ID != want.ID || got.Role != string(want.Role) || got.Content != want.Content {
			t.Fatalf("wrong message at %d", i)
		}
	}
}
