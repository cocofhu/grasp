package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/onboarding"
	artifacthttp "github.com/cocofhu/grasp/plugins/artifact/httpapi"
	artifactroutes "github.com/cocofhu/grasp/plugins/artifact/routes"
	"github.com/cocofhu/grasp/plugins/conversation/platformstatus"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/router"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	"github.com/cocofhu/grasp/plugins/page-harness/embed"
	preview "github.com/cocofhu/grasp/plugins/preview"
	previewtest "github.com/cocofhu/grasp/plugins/preview/previewtest"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	projectlifecycle "github.com/cocofhu/grasp/plugins/projects/lifecycle"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	referenceroutes "github.com/cocofhu/grasp/plugins/reference/routes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
	"github.com/cocofhu/grasp/plugins/storage/database"
	ledgerqueries "github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

type harness struct {
	features               plugintest.Assembly
	previewPolicy          *preview.Policy
	artifacts              attachments.Service
	routes                 router.RouteInputs
	r                      http.Handler
	h                      *handlers.Handlers
	agents                 *agentcatalog.Service
	sharedAgent            *agentcatalog.Shared
	db                     *gorm.DB
	drawer                 *embed.Store
	payloadRoot            string
	host                   *mcp.Host
	cookie                 string
	fg                     *sandboxtest.FakeGateway
	mgr                    *gateway.Manager
	onboardingCredentials  *credential.Service
	onboardingRepositories *repositories.Service
}

// The test fixtures are concrete where setup needs operations outside the HTTP port.

func (hn *harness) sandboxService() *resident.Service { return hn.h.Sbx.(*resident.Service) }

func (hn *harness) conversationService() *sessionapp.Service {
	return hn.h.Conversation.(*sessionapp.Service)
}

func (hn *harness) credentials() *credential.Service { return hn.h.Credentials.(*credential.Service) }

func (hn *harness) shutdownCoordinator() *lifecycle.Coordinator {
	return hn.h.Shutdown.(*lifecycle.Coordinator)
}

func newPreviewFixture(db *gorm.DB, mgr preview.Runtime) *preview.Service {
	return previewtest.New(db, mgr, preview.Options{})
}

func (hn *harness) agentPreview() *preview.Service {
	return previewtest.New(hn.db, hn.mgr, preview.Options{Agents: hn.agents, Policy: hn.previewPolicy})
}

func newHarness(t *testing.T, options ...sessiontest.Chatter) *harness {
	t.Helper()
	return newHarnessWithInputs(t, plugintest.NodeInputs{}, options...)
}

func newHarnessWithInputs(t *testing.T, inputs plugintest.NodeInputs, options ...sessiontest.Chatter) *harness {
	t.Helper()
	return newHarnessWithTools(t, inputs, mcp.ToolInputs{}, options...)
}

func newHarnessWithTools(t *testing.T, inputs plugintest.NodeInputs, tools mcp.ToolInputs, options ...sessiontest.Chatter) *harness {
	t.Helper()
	return newHarnessWithCatalog(t, inputs, tools, nil, options...)
}

func newOnboardingHTTPHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithCatalog(t, plugintest.NodeInputs{}, mcp.ToolInputs{}, func(db *gorm.DB, shared *agentcatalog.Shared) agentcatalog.Options {
		connections := lifecycletest.NewConnections(db)
		configurations := modelcatalog.NewConfigurations(db)
		return agentcatalog.Options{
			Shared: shared,
			ResolveModelConfiguration: func(binding *modelrouting.AgentBinding) (string, error) {
				cfg, err := configurations.Get(binding.ConfigurationID)
				if err != nil {
					return "", err
				}
				_, err = connections.ResolveConfiguration(string(cfg.Backend), *binding)
				return string(cfg.Backend), err
			},
			ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
				_, err := connections.ResolveConfiguration(backend, *binding)
				return err
			},
		}
	})
}

func newHarnessWithCatalog(t *testing.T, inputs plugintest.NodeInputs, tools mcp.ToolInputs, configure func(*gorm.DB, *agentcatalog.Shared) agentcatalog.Options, options ...sessiontest.Chatter) *harness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dbDir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dbDir, "h.db"))
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	sessionRecords := conversation.NewRecords(db)
	host := mcp.NewTransport()
	exposePolicy, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com", Connections: []sandboxsettings.PreviewConnection{{ConnID: "local", BaseURL: "https://apps.other.test"}},
	})
	if err != nil {
		t.Fatalf("preview expose policy: %v", err)
	}
	sharedAgent := agentcatalogtest.NewShared(t.TempDir())
	var catalogOptions agentcatalog.Options
	if configure != nil {
		catalogOptions = configure(db, sharedAgent)
	}
	skills := agentcatalogtest.NewWithOptions(t.TempDir(), catalogOptions)
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, host, resident.Options{
		Max: 2, IdleTTL: time.Minute,
		ModelBinding: func(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
			if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
				return modelrouting.Resolved{}, err
			}
			return modelrouting.Resolved{Backend: clicatalog.Backend(backend), Binding: modelrouting.Binding{Kind: "platform", CredentialID: "handler-model-key", ModelID: "auto"}, CredentialID: "handler-model-key", Secret: "test-key"}, nil
		},
	}, ledgertest.Writer(db))
	issues := preview.NewIssues(db, nil)
	auditSvc := audit.New(db)
	t.Cleanup(func() {
		_ = database.Close(db)
	})
	authtest.SeedAccount(t, db, "admin", "fixture-password", false)
	accounts := identity.NewAuth(db, func() *config.Config { return &config.Config{} })
	authSvc := auth.NewHTTP(accounts.Ports)
	installationSvc := installation.New(db)
	onboardingCredentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	repoLifecycle := projectlifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db))
	onboardingRepositories := repositories.New(db, onboardingCredentials.ResolveGitValue, repoLifecycle)
	onboardingModels := onboarding.NewModelSelection(modelcatalog.NewConfigurations(db), lifecycletest.NewConnections(db).ResolveConfiguration)
	projectSvc := projects.New(db, onboardingRepositories, sbx.AcquireProject, nil)
	sbx.SetProjectValidator(projectSvc.Validate)
	var backend sessionapp.Backend
	if len(options) > 0 {
		backend = sessiontest.Backend{Chat: options[0]}
	}
	stores := sessiontest.Stores(db, onboardingRepositories)
	conversationSvc := sessionapp.Open(stores, sbx, skills, backend)
	projectSvc.SetWorkspaceSessions(conversationSvc)
	conversationSvc.SetProjects(projectSvc, sbx)
	bindings := sessionapp.BindingLookup{
		ChatBinding: stores.Turns.Active.ChatBinding, Residents: stores.Residents,
		Agents: skills, CheckMembership: accounts.CheckMembership,
	}
	features := plugintest.WithHistory(t, db, inputs, history.New(sessionRecords, bindings.History), stores.References)
	var artifactStore attachments.Service
	var h *handlers.Handlers
	tools.AgentLoop.CreateSession = conversationSvc.CreateSessionTool
	tools.AgentLoop.SendMessage = conversationSvc.SendMessageTool
	tools.AgentLoop.ListSessions = conversationSvc.ListSessionsTool
	tools.AgentLoop.GetMessages = conversationSvc.GetMessagesTool
	tools.Preview.SetPreview = func(ctx context.Context, call toolapi.Invocation) (string, bool) {
		svc, _ := h.Preview.(*preview.Service)
		return svc.SetPreview(ctx, call)
	}
	if provider := features.Artifacts; provider != nil {
		artifactStore = provider.Service
		toolregtest.SetArtifacts(&tools, provider.Service, provider.Delivery)
	}
	toolregtest.SetReferences(&tools, features.Reader())
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	host.AddScopeSource(func(id string) (string, bool, bool) {
		chat, err := bindings.ChatBinding(t.Context(), id)
		_, live := bindings.Capabilities(id)
		return "fixture-" + chat.ChatID, live, err == nil
	})
	h = &handlers.Handlers{Ping: func(ctx context.Context) error {
		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		return sqlDB.PingContext(ctx)
	}, Conversation: conversationSvc, Projects: projectSvc,
		Installation: installationSvc,
		Agents:       skills,
		SharedAgent:  sharedAgent,
		Sbx:          sbx,
		MCP:          host,

		Auth:       authSvc,
		Issues:     issues,
		Audit:      auditSvc,
		Onboarding: onboarding.New(skills, sharedAgent, onboardingModels),
		WebEnabled: plugintest.Selected("web"),
	}
	if features.PageHarness != nil {
		if err := h.InstallPageHarness(*features.PageHarness); err != nil {
			t.Fatal(err)
		}
	}
	var routes router.RouteInputs
	routes.Agent.Catalog = skills
	routes.Projects.Repositories = onboardingRepositories
	routes.Usage.Ledger = ledgerqueries.ReaderFor(db)
	routes.Usage.Pricing = pricingconfig.New(db)
	routes.Conversation.PlatformStatus = platformstatus.New(ledgerqueries.ReaderFor(db), conversation.PlatformCounter(sessionRecords, turnqueue.NewPendingStore(db).StartedSessionIDs))
	hn := &harness{
		features:      features,
		previewPolicy: exposePolicy,
		routes:        routes, h: h, db: db, host: host,
		agents: skills, sharedAgent: sharedAgent,
		payloadRoot: filepath.Join(dbDir, "payloads"), fg: fg, mgr: mgr,
		onboardingCredentials: onboardingCredentials, onboardingRepositories: onboardingRepositories,
	}
	if embedSelected() {
		hn.drawer = embed.NewStore(db)
	}
	hn.mountFileRoutes(artifactStore)
	hn.cookie = hn.login(t)
	return hn
}

func (hn *harness) mountFileRoutes(artifactStore attachments.Service) {
	hn.artifacts, hn.h.SessionArtifacts = artifactStore, artifactStore
	// Optional fields disappear from the generated table in reduced profiles.
	table := reflect.ValueOf(&hn.routes).Elem()
	if field := table.FieldByName("Artifact"); field.IsValid() {
		field.Set(reflect.ValueOf(artifactroutes.Inputs{Service: artifactStore, MCP: hn.host}))
	}
	if field := table.FieldByName("Reference"); field.IsValid() {
		in := referenceroutes.Inputs{MCP: hn.host, Search: hn.features.Searcher(), Reader: hn.features.Reader()}
		if artifactStore != nil {
			in.Downloads = artifacthttp.Downloads{Files: artifactStore}
		}
		field.Set(reflect.ValueOf(in))
	}
	hn.r = hn.routes.Router(hn.h, nil)
}

func (hn *harness) login(t *testing.T) string {
	t.Helper()
	w := httptest.NewRecorder()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "fixture-password"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	hn.r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c.Value
		}
	}
	t.Fatal("no session cookie")
	return ""
}

func (hn *harness) do(method, path string, body any) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if hn.cookie != "" && !isAuthWhitelist(path) {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	}
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	return w
}

func isAuthWhitelist(path string) bool {
	switch path {
	case "/api/health", "/api/live", "/api/auth/login", "/api/auth/logout":
		return true
	default:
		return false
	}
}

func TestHealthAndDashboard(t *testing.T) {
	h := newHarness(t)
	if w := h.do("GET", "/api/health", nil); w.Code != 200 {
		t.Fatalf("health: %d", w.Code)
	}
	w := h.do("GET", "/api/stats/platform-status?utcOffsetMinutes=480", nil)
	if w.Code != 200 {
		t.Fatalf("platform-status: %d %s", w.Code, w.Body.String())
	}
	var st map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"runningCount", "asOf", "timezone", "cumulativeTokens", "todayTokens"} {
		if _, ok := st[key]; !ok {
			t.Fatalf("platform-status missing %s: %v", key, st)
		}
	}
}

func TestAuthEndpoints(t *testing.T) {
	h := newHarness(t)
	if w := h.doWithCookie("GET", "/api/conversations", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth sessions: %d", w.Code)
	}
	cookie := h.cookie
	if w := h.doWithCookie("GET", "/api/conversations", nil, cookie); w.Code != 200 {
		t.Fatalf("auth sessions: %d %s", w.Code, w.Body.String())
	}
	if w := h.doWithCookie("POST", "/api/auth/logout", nil, cookie); w.Code != 200 {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := h.doWithCookie("GET", "/api/auth/me", nil, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", w.Code)
	}
}

func (hn *harness) httpGet(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if hn.cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	}
	return http.DefaultClient.Do(req)
}

func (hn *harness) wsHeader() http.Header {
	h := http.Header{}
	if hn.cookie != "" {
		h.Add("Cookie", auth.CookieName+"="+hn.cookie)
	}
	return h
}

func (hn *harness) doWithCookie(method, path string, body any, cookie string) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	return w
}

func TestAgentEndpoints(t *testing.T) {
	h := newHarness(t)
	if w := h.do("GET", "/api/agents", nil); w.Code != 200 {
		t.Fatalf("list: %d", w.Code)
	}
	// Create bad body.
	if w := h.do("POST", "/api/agents", "bad"); w.Code != 400 {
		t.Fatalf("create bad: %d", w.Code)
	}
	// Create no name.
	if w := h.do("POST", "/api/agents", map[string]any{"acpBackend": "cursor", "name": ""}); w.Code != 400 {
		t.Fatalf("create no name: %d", w.Code)
	}
	// Create ok.
	if w := h.do("POST", "/api/agents", map[string]any{"acpBackend": "cursor", "name": "a1"}); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	// Conflict.
	if w := h.do("POST", "/api/agents", map[string]any{"acpBackend": "cursor", "name": "a1"}); w.Code != 409 {
		t.Fatalf("conflict: %d", w.Code)
	}
	// A removed template selector cannot inject instructions or grant tools.
	if w := h.do("POST", "/api/agents", map[string]any{"name": "plain", "acpBackend": "cursor", "templateId": "test_review"}); w.Code != http.StatusCreated {
		t.Fatalf("create Agent: %d %s", w.Code, w.Body)
	}
	if a, ok := h.agents.Get("plain"); !ok || len(a.Files) != 0 || len(a.MCP) != 0 || a.Capabilities != nil {
		t.Fatalf("unexpected grants: %+v", a)
	}
	if w := h.do("GET", "/api/agents/a1", nil); w.Code != 200 {
		t.Fatalf("get: %d", w.Code)
	}
	if w := h.do("GET", "/api/agents/ghost", nil); w.Code != 404 {
		t.Fatalf("get missing: %d", w.Code)
	}
	// Save (PUT).
	if w := h.do("PUT", "/api/agents/a1", map[string]any{"acpBackend": "cursor", "name": "a1"}); w.Code != 200 {
		t.Fatalf("save: %d", w.Code)
	}
	if w := h.do("PUT", "/api/agents/a1", "bad"); w.Code != 400 {
		t.Fatalf("save bad: %d", w.Code)
	}
	// Rename.
	if w := h.do("POST", "/api/agents/a1/rename", "bad"); w.Code != 400 {
		t.Fatalf("rename bad: %d", w.Code)
	}
	if w := h.do("POST", "/api/agents/a1/rename", map[string]any{"name": ""}); w.Code != 400 {
		t.Fatalf("rename empty: %d", w.Code)
	}
	if w := h.do("POST", "/api/agents/ghost/rename", map[string]any{"name": "z"}); w.Code != 404 {
		t.Fatalf("rename missing: %d", w.Code)
	}
	if w := h.do("POST", "/api/agents/a1/rename", map[string]any{"name": "a2"}); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	// Delete.
	if w := h.do("DELETE", "/api/agents/a2", nil); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
}

func TestSandboxEndpoints(t *testing.T) {
	h := newHarness(t)
	// List (empty).
	if w := h.do("GET", "/api/sandboxes", nil); w.Code != 200 {
		t.Fatalf("list: %d", w.Code)
	}
	// Cleanup.
	if w := h.do("POST", "/api/sandboxes/cleanup", nil); w.Code != 200 {
		t.Fatalf("cleanup: %d", w.Code)
	}
	// Bad id.
	if w := h.do("GET", "/api/sandboxes/abc", nil); w.Code != 400 {
		t.Fatalf("get bad id: %d", w.Code)
	}
	// Missing.
	if w := h.do("GET", "/api/sandboxes/999", nil); w.Code != 404 {
		t.Fatalf("get missing: %d", w.Code)
	}
	if w := h.do("POST", "/api/sandboxes/abc/stop", nil); w.Code != 400 {
		t.Fatalf("stop bad id: %d", w.Code)
	}
	if w := h.do("DELETE", "/api/sandboxes/abc", nil); w.Code != 404 {
		t.Fatalf("destroy bad id: %d", w.Code)
	}
	// Seed a stopped sandbox and exercise stop/log endpoints.
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin", Name: sandboxtest.LocalID("grasp-sb-h1"), Status: "stopped"})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sandboxtest.LocalID("grasp-sb-h1")).First(&row)
	if w := h.do("GET", "/api/sandboxes/999/log", nil); w.Code != 404 {
		t.Fatalf("log missing: %d", w.Code)
	}
	// Log endpoint (not found archive -> found:false but 200).
	path := "/api/sandboxes/" + uintToStr(row.ID)
	if w := h.do("GET", path+"/log", nil); w.Code != 200 {
		t.Fatalf("log: %d", w.Code)
	}

	if w := h.do("POST", path+"/stop", nil); w.Code != 200 {
		t.Fatalf("stop: %d %s", w.Code, w.Body)
	}
	if w := h.do("DELETE", path, nil); w.Code != 404 {
		t.Fatalf("destroy: %d", w.Code)
	}
}

func TestSandboxProxyEndpoints(t *testing.T) {
	h := newHarness(t)
	if w := h.do("GET", "/sandbox/abc/", nil); w.Code != 400 {
		t.Fatalf("proxy bad id: %d", w.Code)
	}
	if w := h.do("GET", "/sandbox-bridge/abc/", nil); w.Code != 404 {
		t.Fatalf("bridge proxy bad id: %d", w.Code)
	}
	if w := h.do("GET", "/sandbox-acp/abc/", nil); w.Code != 404 {
		t.Fatalf("removed /sandbox-acp mount: %d", w.Code)
	}
	// No code-server / no acp -> 404.
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin", Name: sandboxtest.LocalID("grasp-sb-p1"), Status: "running"})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sandboxtest.LocalID("grasp-sb-p1")).First(&row)
	if w := h.do("GET", "/sandbox/"+uintToStr(row.ID)+"/", nil); w.Code != 404 {
		t.Fatalf("proxy no cs: %d", w.Code)
	}
	if w := h.do("GET", "/sandbox-bridge/"+uintToStr(row.ID)+"/", nil); w.Code != 404 {
		t.Fatalf("bridge proxy no acp: %d", w.Code)
	}
}

func TestSandboxProxySuccess(t *testing.T) {
	h := newHarness(t)
	// Only code-server has a generic browser mount.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("upstream-ok"))
	}))
	defer upstream.Close()
	upHost := strings.TrimPrefix(upstream.URL, "http://")

	sbName := sandboxtest.LocalID("grasp-sb-px")
	h.fg.RuntimeBinding = "launch-" + sbName
	h.fg.Seed(sbName)
	h.fg.ServeIDE(sbName, upHost)
	h.fg.SetEndpoints(sbName, map[string]string{
		"session": upHost,
		"ssh":     "127.0.0.1:2222",
	})
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin", Name: sbName, Status: "running", SupportsIDE: true, SupportsACP: true})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sbName).First(&row)

	// The reverse proxy needs a real ResponseWriter (Flusher/Hijacker), so run
	// against a live test server rather than a recorder.
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	resp, err := h.httpGet(srv.URL + "/sandbox/" + uintToStr(row.ID) + "/foo")
	if err != nil {
		t.Fatalf("code-server proxy: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("code-server proxy status: %d", resp.StatusCode)
	}
	resp2, err := h.httpGet(srv.URL + "/sandbox-bridge/" + uintToStr(row.ID) + "/bar")
	if err != nil {
		t.Fatalf("bridge proxy: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != 404 {
		t.Fatalf("retired bridge proxy status: %d", resp2.StatusCode)
	}
}

func TestSandboxProxyAutoLogin(t *testing.T) {
	h := newHarness(t)
	loginHits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" && r.Method == http.MethodPost {
			loginHits++
			_ = r.ParseForm()
			if r.Form.Get("password") != "tok-secret" {
				http.Error(w, "bad password", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "key", Value: "sess", Path: "/"})
			w.WriteHeader(http.StatusFound)
			return
		}
		if cookie, err := r.Cookie("key"); err != nil || cookie.Value != "sess" {
			http.Error(w, "need login", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("ide-ok"))
	}))
	defer upstream.Close()
	upHost := strings.TrimPrefix(upstream.URL, "http://")

	sbName := sandboxtest.LocalID("grasp-sb-autologin")
	h.fg.RuntimeBinding = "launch-" + sbName
	h.fg.Seed(sbName)
	h.fg.ServeIDE(sbName, upHost)
	h.fg.SetEndpoints(sbName, map[string]string{
		"session": upHost,
		"ssh":     "127.0.0.1:2222",
	})
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin",
		Name: sbName, Status: "running",
		SupportsIDE: true, SupportsACP: true, Token: "tok-secret",
	})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sbName).First(&row)

	srv := httptest.NewServer(h.r)
	defer srv.Close()
	resp, err := h.httpGet(srv.URL + "/sandbox/" + uintToStr(row.ID) + "/")
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if string(body) != "ide-ok" {
		t.Fatalf("body = %q, want ide-ok", body)
	}
	if loginHits != 1 {
		t.Fatalf("login hits = %d, want 1", loginHits)
	}
	found := false
	for _, c := range resp.Cookies() {
		if c.Name == "key" && c.Value == "sess" && strings.HasPrefix(c.Path, "/sandbox/") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing mounted key cookie; got %#v", resp.Cookies())
	}
}

func TestSandboxProxyIgnoresAdvertisedHostPort(t *testing.T) {
	h := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	upHost := strings.TrimPrefix(upstream.URL, "http://")
	_, portStr, _ := strings.Cut(upHost, ":")

	// Only the named stream can reach the editor.
	sbName := sandboxtest.LocalID("grasp-sb-nonloop")
	wantIDE := "10.42.9.9:" + portStr
	h.fg.RuntimeBinding = "launch-" + sbName
	h.fg.Seed(sbName)
	h.fg.SetEndpoints(sbName, map[string]string{
		"ide":     wantIDE,
		"session": "10.42.9.10:" + portStr,
		"ssh":     "10.42.9.9:22",
	})
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin",
		Name: sbName, Status: "running",
		SupportsIDE: true, SupportsACP: true,
	})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sbName).First(&row)

	h.fg.ServeIDE(sbName, upHost)
	path := "/sandbox/" + uintToStr(row.ID) + "/?host=" + wantIDE + "&port=22"
	srv := httptest.NewServer(h.r)
	defer srv.Close()
	get := func() (int, string) {
		t.Helper()
		resp, err := h.httpGet(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(body)
	}
	if code, body := get(); code != http.StatusOK || body != "ok" {
		t.Fatalf("named IDE stream: %d %q", code, body)
	}
	h.fg.ServeIDE(sbName, "")
	h.fg.SetEndpoints(sbName, map[string]string{"ide": upHost})
	if code, body := get(); code != http.StatusBadGateway || strings.Contains(body, upHost) {
		t.Fatalf("used advertised address after stream failure: %d %q", code, body)
	}
}

// closedLocalAddr binds 127.0.0.1:0 then closes so dials fail with
// connection-refused immediately (avoids TEST-NET blackhole i/o waits that
// inflate package wall time under cold/slow runners).
func closedLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestSandboxProxyErrorHandler(t *testing.T) {
	h := newHarness(t)
	sbName := sandboxtest.LocalID("grasp-sb-unreach")
	// Closed local ports → instant dial failure into ReverseProxy ErrorHandler.
	dialIDE := closedLocalAddr(t)
	h.fg.RuntimeBinding = "launch-" + sbName
	h.fg.Seed(sbName)
	h.fg.ServeIDE(sbName, dialIDE)
	h.fg.SetEndpoints(sbName, map[string]string{
		"session": "127.0.0.1:1",
		"ssh":     "127.0.0.1:1",
	})
	h.db.Create(&sandboxschema.Sandbox{ProjectID: "test-project", ProjectOwner: "admin",
		Name: sbName, Status: "running",
		SupportsIDE: true, SupportsACP: true,
	})
	var row sandboxschema.Sandbox
	h.db.Where("name = ?", sbName).First(&row)

	srv := httptest.NewServer(h.r)
	defer srv.Close()

	assertFriendly := func(t *testing.T, path, channel, dial string) {
		t.Helper()
		resp, err := h.httpGet(srv.URL + path)
		if err != nil {
			t.Fatalf("%s: %v", channel, err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("%s status = %d, want 502; body=%s", channel, resp.StatusCode, body)
		}
		s := string(body)
		if !strings.Contains(s, dial) {
			t.Fatalf("%s error page missing dial target %q; body=%s", channel, dial, s)
		}
		if !strings.Contains(s, channel) {
			t.Fatalf("%s error page missing channel label; body=%s", channel, s)
		}
		if !strings.Contains(s, "通道不可达") {
			t.Fatalf("%s error page missing friendly copy; body=%s", channel, s)
		}
	}

	id := uintToStr(row.ID)

	assertFriendly(t, "/sandbox/"+id+"/", "IDE", dialIDE)
}

func TestMCPRPCEndpoint(t *testing.T) {
	h := newHarness(t)
	// Unauthorized (no token).
	if w := h.do("POST", "/mcp/sessions/chat1", map[string]any{}); w.Code != 401 {
		t.Fatalf("mcp unauthorized: %d", w.Code)
	}
	tok := mcptest.Grant(h.host, "chat1")
	// GET requires a session created by initialize.
	req := httptest.NewRequest("GET", "/mcp/sessions/chat1", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("mcp GET without session: %d", w.Code)
	}
	// POST JSON-RPC ping.
	req = httptest.NewRequest("POST", "/mcp/sessions/chat1", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("mcp POST ping: %d %s", w.Code, w.Body)
	}
}

func TestSPAFallback(t *testing.T) {
	h := newHarness(t)
	// Unknown API path -> 404.
	if w := h.do("GET", "/api/unknown", nil); w.Code != 404 {
		t.Fatalf("api unknown: %d", w.Code)
	}
	// Unknown mcp path -> 404.
	if w := h.do("GET", "/mcp/whatever", nil); w.Code != 404 {
		t.Fatalf("mcp unknown: %d", w.Code)
	}
	// Non-API deep link -> falls to index.html file (may be 404 if absent, but
	// exercises the NoRoute handler branch).
	h.do("GET", "/some/spa/route", nil)
}

func uintToStr(u uint) string {
	return strconv.FormatUint(uint64(u), 10)
}

// TestAgentErrorBranches covers the 400 validation branches of the agent
// save/rename handlers.
func TestAgentErrorBranches(t *testing.T) {
	h := newHarness(t)
	// Seed two agents to rename around.
	_ = h.agents.Save(agentapi.Agent{AcpBackend: clicatalog.BackendCursor, Name: "keep"})
	_ = h.agents.Save(agentapi.Agent{AcpBackend: clicatalog.BackendCursor, Name: "taken"})

	// SaveAgent with a malformed body -> 400.
	if w := h.do("PUT", "/api/agents/keep", "not-json"); w.Code != 400 {
		t.Errorf("save bad body: %d", w.Code)
	}
	// RenameAgent malformed body -> 400.
	if w := h.do("POST", "/api/agents/keep/rename", "not-json"); w.Code != 400 {
		t.Errorf("rename bad body: %d", w.Code)
	}
	// RenameAgent empty name -> 400.
	if w := h.do("POST", "/api/agents/keep/rename", map[string]any{"name": "  "}); w.Code != 400 {
		t.Errorf("rename empty: %d", w.Code)
	}
	// RenameAgent onto an existing name -> conflict/error.
	if w := h.do("POST", "/api/agents/keep/rename", map[string]any{"name": "taken"}); w.Code < 400 {
		t.Errorf("rename conflict: %d", w.Code)
	}
}

func TestDoctorArtifactSessionIsLoopbackAndTokenProtected(t *testing.T) {
	plugintest.Requires(t, "artifact")
	t.Setenv("GRASP_DOCTOR_TOKEN", "doctor-secret")
	h := newHarness(t)

	request := func(method, path string, headers map[string]string, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remoteAddr
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		h.r.ServeHTTP(w, req)
		return w
	}

	w := request(http.MethodPost, "/_internal/doctor/artifact-sessions",
		map[string]string{"Authorization": "Bearer doctor-secret"}, "192.0.2.1:1234")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("non-loopback status = %d", w.Code)
	}

	w = request(http.MethodPost, "/_internal/doctor/artifact-sessions",
		map[string]string{"Authorization": "Bearer doctor-secret"}, "127.0.0.1:1234")
	if w.Code != http.StatusCreated {
		t.Fatalf("start status = %d, body=%s", w.Code, w.Body.String())
	}
	var session map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if session["id"] == "" || session["session_a"] == "" || session["token_a"] == "" || session["cleanup_token"] == "" {
		t.Fatalf("incomplete session: %#v", session)
	}

	w = request(http.MethodDelete, "/_internal/doctor/artifact-sessions/"+session["id"], map[string]string{
		"Authorization":          "Bearer doctor-secret",
		"X-Grasp-Doctor-Cleanup": session["cleanup_token"],
	}, "127.0.0.1:1234")
	if w.Code != http.StatusNoContent {
		t.Fatalf("cleanup status = %d, body=%s", w.Code, w.Body.String())
	}
}

// seedInstallation configures the installation profile directly.
func (hn *harness) seedInstallation(body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(b, &in)
	p, err := hn.h.Installation.Installation()
	w := httptest.NewRecorder()
	if err != nil {
		w.WriteHeader(500)
		return w
	}
	name := in.Name
	if name == "" {
		name = p.Name
	}
	p, err = hn.h.Installation.Update(installationapi.InstallationPatch{Name: &name, Description: &in.Description})
	if err != nil {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return w
	}
	return hn.do(http.MethodGet, "/api/installation", nil)
}

const publicHost = "example.test"

func parseJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("json: %v body=%s", err, w.Body.String())
	}
	return m
}

func TestSandboxOwnerBoundRequests(t *testing.T) {
	h := newHarness(t)
	rows := []sandboxschema.Sandbox{
		{ProjectID: "mine", ProjectOwner: "admin", Name: sandboxtest.LocalID("mine"), Status: "stopped"},
		{ProjectID: "foreign", ProjectOwner: "other", Name: sandboxtest.LocalID("foreign"), Status: "running", SupportsIDE: true},
	}
	if err := h.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	list := h.do(http.MethodGet, "/api/sandboxes", nil)
	var views []struct{ ID uint }
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &views) != nil || len(views) != 1 || views[0].ID != rows[0].ID {
		t.Fatalf("owner inventory: %d %s", list.Code, list.Body.String())
	}
	id := uintToStr(rows[1].ID)
	for _, path := range []string{"/api/sandboxes/" + id, "/api/sandboxes/" + id + "/desktop", "/sandbox/" + id + "/", "/sandbox-vnc/" + id + "/ws", "/sandbox-audio/" + id + "/ws"} {
		if w := h.do(http.MethodGet, path, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: expected hidden sandbox, got %d %s", path, w.Code, w.Body.String())
		}
	}
}
