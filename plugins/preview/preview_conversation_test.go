package preview_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	preview "github.com/cocofhu/grasp/plugins/preview"
	previewtest "github.com/cocofhu/grasp/plugins/preview/previewtest"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func TestPreviewServiceConversationLookupAndPermissions(t *testing.T) {
	for _, tc := range []previewAccessCase{
		{name: "shared resident", wantLookup: true, wantDirect: true, wantBinding: true},
		{name: "wrong project owner", change: func(sb *sandboxschema.Sandbox, _ *conversationschema.Conversation, _ *agentapi.Agent) {
			sb.ProjectOwner = "other"
		}},
		{name: "unnamed sandbox", change: func(sb *sandboxschema.Sandbox, _ *conversationschema.Conversation, _ *agentapi.Agent) { sb.Name = "" }},
		{name: "missing session", noSession: true},
		{name: "previous restart generation", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.SandboxID++
		}},
		{name: "wrong session", change: func(sb *sandboxschema.Sandbox, _ *conversationschema.Conversation, _ *agentapi.Agent) {
			sb.ProjectID = ""
		}},
		{name: "wrong agent", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.AgentName = "other-agent"
		}, wantLookup: true},
		{name: "closed session", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.Status = sessionstate.Closed
		}},
		{name: "starting session", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.Status = sessionstate.Starting
		}},
		{name: "failed session", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.Status = sessionstate.Error
		}},
		{name: "other project", change: func(_ *sandboxschema.Sandbox, session *conversationschema.Conversation, _ *agentapi.Agent) {
			session.ProjectID = "other"
		}},
		{name: "no preview grant", change: func(_ *sandboxschema.Sandbox, _ *conversationschema.Conversation, agent *agentapi.Agent) {
			agent.Capabilities.Tools = nil
		}, wantLookup: true, wantBinding: true},
		{name: "nil capabilities", change: func(_ *sandboxschema.Sandbox, _ *conversationschema.Conversation, agent *agentapi.Agent) {
			agent.Capabilities = nil
		}, wantLookup: true, wantBinding: true},
		{name: "deleted agent", noAgent: true, wantLookup: true},
		{name: "missing catalog", noCatalog: true, wantLookup: true},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestPreviewSessionOwnsDrawer(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	project := "shared"
	sb := sandboxschema.Sandbox{Name: "shared", ProjectID: project, ProjectOwner: "owner", Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"chat-a", "chat-b"} {
		session := conversationschema.Conversation{ID: id, ProjectID: project, UserID: "owner", AgentName: id, SandboxID: sb.ID, Status: sessionstate.Running, WorkDir: id}
		if err := db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := svc.ConversationPreviewSession("chat-a", "other"); ok {
		t.Fatal("foreign owner")
	}
	for _, id := range []string{"chat-a", "chat-b"} {
		if binding, ok := svc.ConversationPreviewSession(id, "owner"); !ok || binding.Profile != id || binding.SessionID != id || binding.WorkDir != id {
			t.Fatalf("wrong binding %+v", binding)
		}
	}
	if err := db.Migrator().DropTable(&sandboxschema.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.ConversationPreviewSession("chat-a", "owner"); ok {
		t.Fatal("broken resident")
	}
}

func TestPreviewServiceConversationSetPreview(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	agents := agentcatalogtest.New(t.TempDir())
	agent := agentapi.Agent{Name: "preview-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{
		Tools: []string{grants.ToolSetPreview},
	}}
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}

	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(app.Close)
	fg := sandboxtest.New(t)
	fg.RuntimeBinding = "launch-preview"
	fg.Seed(sandboxtest.LocalID("sb-conversation"))
	fg.SetEndpoints(sandboxtest.LocalID("sb-conversation"), map[string]string{"session": "127.0.0.1:34567", "ssh": "127.0.0.1:2222", "3080": app.Listener.Addr().String()})
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	exposePolicy, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com", Connections: []sandboxsettings.PreviewConnection{{ConnID: "local", BaseURL: "https://apps.other.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := previewtest.New(db, mgr, preview.Options{Agents: agents, Policy: exposePolicy})
	host := mcp.NewTransport()
	tools := host.ToolInputs()
	tools.Preview.SetPreview = svc.SetPreview
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	bindings := previewtest.Bindings(db)
	bindings.Agents = agents
	host.AddScopeSource(func(id string) (string, bool, bool) {
		chat, err := bindings.ChatBinding(t.Context(), id)
		_, live := bindings.Capabilities(id)
		return "fixture-" + chat.ChatID, live, err == nil
	})
	const sessionID = "chat-id"
	project := "f"
	token := "fixture-guest-chat"
	host.SetActiveSession(sessionID, agent.Capabilities.Clone())
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("sb-conversation"), Token: "guest-token", ProjectOwner: "owner", ProjectID: project, Status: "running"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: sessionID, ProjectID: project, UserID: "owner", ChatID: "guest-chat", SandboxID: sb.ID, AgentName: agent.Name, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	var checked bool
	t.Cleanup(fg.Commands.Set(func(_ context.Context, _ string, stdin io.Reader) ([]byte, error) {
		script, err := io.ReadAll(stdin)
		if err != nil {
			return nil, err
		}
		if strings.Contains(string(script), "port=3080\n") && strings.Contains(string(script), "ATTACHED pid=") {
			checked = true
			return []byte("OK pid=4242\n"), nil
		}
		t.Errorf("unexpected sandbox script: %s", script)
		return nil, nil
	}))

	call := toolapi.Invocation{SessionID: sessionID, Token: token, Arguments: map[string]any{"port": 3080, "label": "Conversation app"}}
	if text, isError := mcptest.Call(t, host, grants.ToolSetPreview, call); isError || !strings.Contains(text, "direct preview URL: https://") || strings.Contains(text, "picking script injected") {
		t.Fatalf("set_preview: isError=%v text=%s", isError, text)
	}
	if !checked {
		t.Fatalf("preview did not check the listener: checked=%v", checked)
	}
	rec, err := svc.ActivePreview(sessionID)
	if err != nil || rec == nil || rec.Port != 3080 || !rec.Healthy || rec.SandboxName != sb.Name || rec.KeepalivePID != 4242 || rec.ExposeKey == "" {
		t.Fatalf("persisted preview = %+v, %v", rec, err)
	}

	payload, err := json.Marshal(rec)
	if err != nil || strings.Contains(string(payload), "keepalivePid") || !strings.Contains(string(payload), rec.DirectURL) {
		t.Fatalf("public preview = %s, %v", payload, err)
	}

	if upstream, healthy := svc.ProbeRegisteredPort(t.Context(), *rec); !healthy || upstream.Target().String() != "http://127.0.0.1:3080" {
		t.Fatalf("registration did not resolve to the live Runtime: %v %t", upstream, healthy)
	}

	host.SetActiveSession(sessionID, &grants.AgentCapabilities{})
	if text, isError := mcptest.Call(t, host, grants.ToolSetPreview, call); !isError {
		t.Fatalf("ungranted Agent registered Conversation preview: %s", text)
	}
}

type previewAccessCase struct {
	name        string
	change      func(*sandboxschema.Sandbox, *conversationschema.Conversation, *agentapi.Agent)
	noSession   bool
	noAgent     bool
	noCatalog   bool
	wantLookup  bool
	wantDirect  bool
	wantBinding bool
}

func (tc previewAccessCase) check(t *testing.T) {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	agents := agentcatalogtest.New(t.TempDir())
	agent := agentapi.Agent{Name: "preview-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{
		Tools: []string{grants.ToolSetPreview},
	}}
	project := "f"
	sb := sandboxschema.Sandbox{ID: 312, Name: sandboxtest.LocalID("sb-conversation"), ProjectID: project, ProjectOwner: "owner", Token: "persisted-token", Status: "running"}
	session := conversationschema.Conversation{ID: "session", ChatID: "current", UserID: "owner", ProjectID: project, AgentName: agent.Name, SandboxID: sb.ID, Status: sessionstate.Running}
	if tc.change != nil {
		tc.change(&sb, &session, &agent)
	}
	if !tc.noAgent {
		if err := agents.Save(agent); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if !tc.noSession {
		if err := db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
	}
	var opts preview.Options
	if !tc.noCatalog {
		opts.Agents = agents
	}
	svc := previewtest.New(db, nil, opts)
	name, ok := svc.SandboxForSession(session.ID)
	if ok != tc.wantLookup || (ok && name != sb.Name) {
		t.Fatalf("SandboxForSession = %q, %v; want lookup %v", name, ok, tc.wantLookup)
	}
	if got := svc.DirectPreview(session.ID); got != tc.wantDirect {
		t.Fatalf("DirectPreview = %v; want %v", got, tc.wantDirect)
	}
	binding, ok := svc.PreviewSandbox(session.ID)
	if ok != tc.wantLookup || (ok && (binding.ID != sb.ID || binding.Token != sb.Token)) {
		t.Fatalf("wrong preview binding for %q", session.ID)
	}
	bindings := previewtest.Bindings(db)
	bindings.Agents = opts.Agents
	caps, ok := bindings.Capabilities(session.ID)
	if ok != tc.wantBinding {
		t.Fatalf("session binding = %v, want %v", ok, tc.wantBinding)
	}
	if ok && caps.CanPreview() != agent.Capabilities.CanPreview() {
		t.Fatalf("binding capabilities = %+v; want %+v", caps, agent.Capabilities)
	}
}
