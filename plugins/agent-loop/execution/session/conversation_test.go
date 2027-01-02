package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/workspaceowner"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/projects/lifecycle"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

// SendWithReferences queues a user turn with explicit @ picks and returns the
// number of turns ahead of it. References only come from refs; the text is
// never parsed for @.
func (s *Service) SendWithReferences(id, user, text string, images []blob.PromptImage, refs []chatref.ReferenceInput, picks ...messageapi.ReactAnnotation) (int, error) {
	result, err := s.QueueTurn(id, user, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text, Images: images, References: refs, Annotations: picks})
	return result.Waiting, err
}

func TestRepositoryValidation(t *testing.T) {
	db := newTestDB(t)
	ps := repositories.New(db, nil, nil)

	cases := []struct {
		name string
		in   repositoryapi.Input
		code apperr.Code
	}{
		{"empty name", repositoryapi.Input{RepoURL: "https://x/y.git"}, "name_required"},
		{"bad url", repositoryapi.Input{Name: "a", RepoURL: "ftp://x"}, "repo_url_invalid"},
		{"bad dir", repositoryapi.Input{Name: "a", RepoURL: "https://x/y.git", RepoDirName: "../up"}, "repo_dir_invalid"},
	}
	for _, tc := range cases {
		_, err := ps.Create(tc.in, "alice")
		var se *ConversationError
		if !errors.As(err, &se) || se.Code != tc.code {
			t.Fatalf("%s: got %v, want code %s", tc.name, err, tc.code)
		}
	}

	p, err := ps.Create(repositoryapi.Input{
		Name: " demo ", RepoURL: "git@github.com:acme/demo.git", DefaultBranch: "main",
	}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "demo" || p.RepoDirName != "demo" || p.DefaultBranch != "main" || p.RepoURL != "git@github.com:acme/demo.git" {
		t.Fatalf("normalized repository: %+v", p)
	}
	if _, err := ps.Create(repositoryapi.Input{Name: "demo", RepoURL: "https://x/y.git"}, "bob"); err == nil {
		t.Fatal("duplicate name should be rejected")
	}
	upd, err := ps.Update(p.ID, repositoryapi.Input{Name: "demo", RepoURL: "https://github.com/acme/demo.git", Description: "kept"})
	if err != nil || upd.RepoURL != "https://github.com/acme/demo.git" || upd.Description != "kept" || upd.RepoDirName != "demo" {
		t.Fatalf("update keeps clone fields: %+v %v", upd, err)
	}
}

func newConversationFixture(t *testing.T, acpPort, maxConversation int) (*Service, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB) {
	t.Helper()
	conversation, sbx, fg, db, _ := newConversationFixtureWithHost(t, acpPort, maxConversation)
	return conversation, sbx, fg, db
}

type conversationFixtureResident struct {
	commands *sandboxtest.Commands
	*SandboxService
	resolve func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
}

func newConversationFixtureWithHost(t *testing.T, acpPort, maxConversation int) (*Service, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, *mcp.Host) {
	t.Helper()
	return newConversationFixtureWithManager(t, acpPort, maxConversation, nil)
}

func newConversationFixtureWithManager(t *testing.T, acpPort, maxConversation int, makeManager func(*sandboxtest.FakeGateway) *gateway.Manager) (*Service, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, *mcp.Host) {
	t.Helper()
	return openConversationFixture(t, newTestDB(t), acpPort, maxConversation, makeManager)
}

func openConversationFixture(t *testing.T, db *gorm.DB, acpPort, maxConversation int, makeManager func(*sandboxtest.FakeGateway) *gateway.Manager) (*Service, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, *mcp.Host) {
	t.Helper()
	if err := db.Create(&modelconfigtest.Configuration{ID: "sandbox-fixture", Name: "Fixture", Backend: "cursor", State: "active", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "k", ModelID: "fixture-model"}}).Error; err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	fg.ACPPort = acpPort
	if makeManager == nil {
		makeManager = func(fg *sandboxtest.FakeGateway) *gateway.Manager {
			return gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, ResourceOwner: sandboxtest.ResourceOwner, WorkspaceDir: "/root/workspace", InjectStore: sandboxrecords.NewBundles(db, databasetest.S3Bucket(t))})
		}
	}
	mgr := makeManager(fg)
	root := t.TempDir()
	configurations := modelcatalog.NewConfigurations(db)
	skills := agentcatalogtest.NewWithOptions(root, agentcatalog.Options{
		ResolveModelConfiguration: func(binding *modelrouting.AgentBinding) (string, error) {
			cfg, err := configurations.Get(binding.ConfigurationID)
			return string(cfg.Backend), err
		},
	})
	if err := skills.Save(agentapi.Agent{
		Name: "agentA", AcpBackend: clicatalog.BackendCursor, ModelBinding: sandboxTestModelBinding(),
		Files: []agentapi.AgentFile{{Path: "rules/a.md", Content: "# a"}},
		Env:   map[string]string{"AGENT_FLAG": "1"},
	}); err != nil {
		t.Fatal(err)
	}
	host := mcp.NewTransport()
	fixture := &conversationFixtureResident{commands: &fg.Commands, resolve: sandboxTestModelResolver}
	resolveGit := func(id string) (envauth.GitCredentialValue, bool) {
		if id == "cred-proj" {
			return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Secret: "ghp-repository", Host: "https://github.com"}, true
		}
		return envauth.GitCredentialValue{}, false
	}
	sbx := NewSandboxService(sandboxtest.ResidentStores(db), mgr, host, SandboxOptions{
		MCPEndpoint: func() string { return "http://mcp.local" }, IdleTTL: time.Minute, Max: maxConversation,
		BridgeReady: func(context.Context, *gateway.Sandbox) error { return nil },
		ModelBinding: func(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
			return fixture.resolve(backend, binding)
		},
		GitCredential: resolveGit,
	}, ledgertest.Writer(db))
	fixture.SandboxService = sbx
	repositories := repositories.New(db, nil, lifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db)))
	conversation := New(db, fixture, skills, repositories)

	projectSvc := projects.New(db, repositories, sbx.AcquireProject, resolveGit)
	sbx.SetProjectValidator(projectSvc.Validate)
	conversation.SetProjects(projectSvc, sbx)
	bindings := BindingLookup{
		ChatBinding: conversation.ChatBinding, Residents: conversation.residentRecords,
		Agents: skills, CheckMembership: conversation.authorize,
	}
	host.AddScopeSource(func(id string) (string, bool, bool) {
		chat, err := bindings.ChatBinding(t.Context(), id)
		_, live := bindings.Capabilities(id)
		return fixtureBearer(chat.ChatID), live, err == nil
	})
	tools := host.ToolInputs()
	tools.AgentLoop.CreateSession = conversation.CreateSessionTool
	tools.AgentLoop.ListSessions = conversation.ListSessionsTool
	tools.AgentLoop.SendMessage = conversation.SendMessageTool
	tools.AgentLoop.GetMessages = conversation.GetMessagesTool
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	plugins := plugintest.UseReferences(t, db, conversation.References)
	if caps := plugins.Artifacts; caps != nil {
		conversation.SetDeliveries(caps.Reads)
	}
	return conversation, sbx, fg, db, host
}

func TestConversationPreviewPickStaysOutOfMessageText(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, _ := newConversationFixture(t, port, 3)
	gate := newGateChat(false)
	conversation.SetChatterForTest(gate)
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	pick := messageapi.ReactAnnotation{Selector: "#heading", OuterHTML: "<h1>Old title</h1>"}
	if _, err := conversation.SendWithReferences(view.ID, "alice", "", nil, nil, pick); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "picked turn", func() bool { return gate.count() == 1 })
	if prompt := gate.snapshot()[0]; !strings.Contains(prompt, "#heading") || !strings.Contains(prompt, "Old title") {
		t.Fatalf("Agent prompt missing pick: %q", prompt)
	}
	messages, err := conversation.Messages(view.ID, "alice")
	if err != nil || len(messages) == 0 || messages[0].Content != "" || len(messages[0].Annotations) != 1 || messages[0].Annotations[0].Selector != "#heading" {
		t.Fatalf("persisted pick: %+v, %v", messages, err)
	}
}

func TestConversationSandboxLimit(t *testing.T) {
	conversation, _, _, db := newConversationFixture(t, 0, 1)
	db.Create(&sandboxschema.Sandbox{Name: "sb-conversation-busy", Status: "running"})
	_, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	var se *ConversationError
	if !errors.As(err, &se) || se.Code != "sandbox_limit" || se.Status != http.StatusConflict {
		t.Fatalf("want conversation_limit, got %v", err)
	}
	var n int64
	db.Model(&conversationschema.Conversation{}).Count(&n)
	if n != 0 {
		t.Fatalf("rejected create must not persist a session, got %d", n)
	}
}

func TestConversationCreateValidation(t *testing.T) {
	conversation, _, _, _ := newConversationFixture(t, 0, 3)
	ctx := context.Background()
	if _, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "nope"}); err == nil {
		t.Fatal("unknown agent should fail")
	}
	if _, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{AgentName: "agentA", ProjectID: "missing"}); err == nil {
		t.Fatal("unknown project should fail")
	}
}

func TestConversationInitialModelMustBelongToConfiguration(t *testing.T) {
	conversation, _, _, db := newConversationFixture(t, 0, 3)
	row := modelconfigtest.Configuration{
		ID: "sandbox-fixture", Name: "Fixture", Backend: "cursor", State: "active",
		Binding: modelrouting.Binding{Kind: "platform", CredentialID: "k", ModelID: "primary", AuxiliaryModelIDs: []string{"aux"}},
	}
	if err := db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	_, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA", InitialModelID: "nope"})
	var se *ConversationError
	if !errors.As(err, &se) || se.Code != "model_not_in_configuration" {
		t.Fatalf("outside model: %v", err)
	}
}

func TestConversationMultiRepoCreate(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, fg, db := newConversationFixture(t, port, 4)
	ctx := context.Background()
	ps := conversation.repositories
	app, err := ps.Create(repositoryapi.Input{
		Name: "app", RepoURL: "https://github.com/acme/app.git", DefaultBranch: "release",
	}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	api, err := ps.Create(repositoryapi.Input{
		Name: "api", RepoURL: "https://github.com/acme/api.git", DefaultBranch: "develop",
	}, "alice")
	if err != nil {
		t.Fatal(err)
	}

	projectID := testProject(t, conversation, []reporef.RepoChoice{{RepositoryID: app.ID}, {RepositoryID: api.ID, Branch: "feat/pay"}})
	v, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{AgentName: "agentA", ProjectID: projectID})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(v.Repos) != 2 || v.Repos[0].RepositoryID != app.ID || v.Repos[1].RepositoryID != api.ID ||
		!strings.HasPrefix(v.Repos[0].Branch, "chat-") || v.Repos[1].Branch != v.Repos[0].Branch {
		t.Fatalf("chat checkouts: %+v", v.Repos)
	}
	if row, err := conversation.Load(v.ID); err != nil || row.WorkDir != ".grasp-spaces/"+row.SpaceID {
		t.Fatalf("chat must have its own working directory: %v", err)
	}
	want := "app|https://github.com/acme/app.git|main,api|https://github.com/acme/api.git|feat/pay"
	checkBootstrap := func() {
		t.Helper()
		loc, err := conversation.projects.Resolve(ctx, "alice", projectID, "")
		if err != nil || !loc.Ready || len(loc.Repos) != 2 {
			t.Fatalf("missing confirmed repositories: %+v %v", loc, err)
		}
		specs := make([]gateway.RepoSpec, len(loc.Repos))
		for i, r := range loc.Repos {
			specs[i] = gateway.RepoSpec{Name: r.RepoDirName, URL: r.RepoURL, Branch: r.Branch}
		}
		if gateway.EncodeRepos(specs) != want {
			t.Fatalf("wrong replacement snapshot: %+v", specs)
		}
	}
	checkBootstrap()
	waitFor(t, "multi repo running", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running && fg.LastCreateEnv()["GIT_REPOS"] == ""
	})
	env := fg.LastCreateEnv()
	if env["APP_ENV"] != "" || env["API_TOKEN"] != "" || env["GITHUB_TOKEN"] != "" {
		t.Fatalf("repository config leaked into env: APP_ENV=%q API_TOKEN=%q GITHUB_TOKEN=%q", env["APP_ENV"], env["API_TOKEN"], env["GITHUB_TOKEN"])
	}

	appRow, _ := ps.Get(app.ID)
	apiRow, _ := ps.Get(api.ID)
	if appRow.LastUsedAt == nil || apiRow.LastUsedAt == nil {
		t.Fatal("every selected repository should record last used")
	}

	active, err := workspaceowner.ActiveRepositorySessions(conversation.db, api.ID)
	if err != nil || len(active) != 1 || active[0].ID != v.ID {
		t.Fatalf("second repo active sessions: %+v %v", active, err)
	}

	if _, err := ps.Update(app.ID, repositoryapi.Input{
		Name: "app", RepoURL: app.RepoURL, DefaultBranch: "dev",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.Close(ctx, v.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.Restart(ctx, v.ID, "alice"); err != nil {
		t.Fatalf("restart: %v", err)
	}
	waitFor(t, "restart snapshot", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	env = fg.LastCreateEnv()
	checkBootstrap()
	if env["GIT_REPOS"] != "" || env["APP_ENV"] != "" {
		t.Fatalf("restart unexpectedly bootstrapped an existing guest: GIT_REPOS=%q APP_ENV=%q", env["GIT_REPOS"], env["APP_ENV"])
	}

	var n int64
	db.Model(&conversationschema.Conversation{}).Where("id = ?", v.ID).Count(&n)
	if n != 1 {
		t.Fatalf("session missing after restart: %d", n)
	}
}

func testProject(t *testing.T, s *Service, repos []reporef.RepoChoice) string {
	t.Helper()
	// The fake gateway has no SSH guest. A project with repositories must
	// receive one checkout confirmation per selection before opening a chat.
	confirmed := 0
	if len(repos) != 0 {
		t.Cleanup(s.sbx.(*conversationFixtureResident).commands.Set(func(_ context.Context, cmd string, _ io.Reader) ([]byte, error) {
			if !strings.Contains(cmd, "python3") {
				return nil, errors.New("unexpected checkout command")
			}
			if confirmed >= len(repos) {
				// The task branch is generated by CreateSpace. Keep the submitted
				// name when confirming the worktree and allow setup to do nothing.
				return json.Marshal(map[string]worktree.CheckoutResult{"result": {BaseSHA: "1234567890123456789012345678901234567890"}})
			}
			// A real checkout reports the resolved HEAD even when no branch was
			// submitted. This fixture's remote HEAD is main for every repository.
			branch := repos[confirmed].Branch
			if branch == "" {
				branch = "main"
			}
			confirmed++
			return json.Marshal(map[string]worktree.CheckoutResult{"result": {Branch: branch, BaseSHA: "1234567890123456789012345678901234567890"}})
		}))
	}
	project, err := s.projects.(*projects.Service).CreateProject(context.Background(), "alice", projectapi.ProjectInput{RequestID: "fafb269a-b46c-4edc-859e-61279a1b5fad", Name: "App", Repos: repos})
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 0 && (confirmed != len(repos) || !project.Spaces[0].Ready) {
		t.Fatalf("unconfirmed root checkout: %+v (%d receipts)", project, confirmed)
	}
	return project.ID
}

func startWithMessage(t *testing.T, s *Service, text string) (*ConversationView, error) {
	v, err := s.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, s, nil), AgentName: "agentA"})
	if err != nil {
		return nil, err
	}
	_, err = s.QueueTurn(v.ID, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text})
	return v, err
}

func TestConversationActiveSessionsCountsEverySnapshotRepo(t *testing.T) {
	db := newTestDB(t)
	running := []reporef.SessionRepo{
		{Position: 0, RepositoryID: "first", Name: "first"},
		{Position: 1, RepositoryID: "second", Name: "second"},
	}
	if err := db.Create(&conversationschema.Conversation{
		ID: "multi", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running, Repos: running,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{
		ID: "starting", UserID: "alice", AgentName: "agentA", Status: sessionstate.Starting, Repos: []reporef.SessionRepo{{RepositoryID: "starting"}},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{
		ID: "closed", UserID: "alice", AgentName: "agentA", Status: sessionstate.Closed,
		Repos: []reporef.SessionRepo{{Position: 0, RepositoryID: "second", Name: "second"}},
	}).Error; err != nil {
		t.Fatal(err)
	}
	second, err := workspaceowner.ActiveRepositorySessions(db, "second")
	if err != nil || len(second) != 1 || second[0].ID != "multi" {
		t.Fatalf("second: %+v %v", second, err)
	}
	starting, err := workspaceowner.ActiveRepositorySessions(db, "starting")
	if err != nil || len(starting) != 1 || starting[0].ID != "starting" {
		t.Fatalf("starting: %+v %v", starting, err)
	}
	if got, err := workspaceowner.ActiveRepositorySessions(db, "missing"); err != nil || len(got) != 0 {
		t.Fatalf("missing: %+v %v", got, err)
	}
}

func TestConversationEmptyInstallation(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, fg, _ := newConversationFixture(t, port, 3)
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Repos) != 0 {
		t.Fatalf("empty workspace: %+v", v.Session)
	}
	waitFor(t, "empty GIT_REPOS", func() bool {
		env := fg.LastCreateEnv()
		return env != nil && env["GIT_REPOS"] == ""
	})
}

// imageChat records the prompt and attachments one Conversation turn hands to the model.
type imageChat struct {
	mu     sync.Mutex
	text   string
	images []blob.PromptImage
	calls  int
	done   chan struct{}
}

func (c *imageChat) ChatWithTimeout(_ context.Context, _ uint, text string, images []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, _ func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.mu.Lock()
	c.calls++
	c.text = text
	c.images = append([]blob.PromptImage(nil), images...)
	c.mu.Unlock()
	select {
	case <-c.done:
	default:
		close(c.done)
	}
	return &tokens.TokenUsage{}, nil, nil
}

func (c *imageChat) Cancel(uint) {}

// deadlineChat records the total limit one Conversation turn hands to the chat layer.
type deadlineChat struct {
	timeout     time.Duration
	hasDeadline bool
	done        chan struct{}
}

func (c *deadlineChat) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, timeout time.Duration, _ *messageapi.ChatExecution, _ func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.timeout = timeout
	_, c.hasDeadline = ctx.Deadline()
	close(c.done)
	return &tokens.TokenUsage{}, nil, nil
}

func (c *deadlineChat) Cancel(uint) {}

func TestConversationTurnHasNoTotalDeadline(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, _ := newConversationFixture(t, port, 3)
	v, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	chat := &deadlineChat{done: make(chan struct{})}
	conversation.SetChatterForTest(chat)
	if _, err := conversation.SendWithReferences(v.ID, "alice", "a long coding task", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.done:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for the Conversation turn")
	}
	if chat.hasDeadline || chat.timeout > 0 {
		t.Fatalf("Conversation turn got a total limit: deadline=%v timeout=%s", chat.hasDeadline, chat.timeout)
	}
}

func TestConversationSendExternalizesImages(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, _, db := newConversationFixture(t, port, 3)
	ctx := context.Background()
	v, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, conversation, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "sandbox ready", func() bool {
		row, err := conversation.Require(v.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})

	chat := &imageChat{done: make(chan struct{})}
	conversation.SetChatterForTest(chat)
	raw := []blob.PromptImage{{Data: "aGVsbG8=", MimeType: "image/png", Name: "shot.png"}}
	if _, err := conversation.SendWithReferences(v.ID, "alice", "", raw, nil); err == nil || !strings.Contains(err.Error(), "blob store not configured") {
		t.Fatalf("missing blob store: %v", err)
	}
	if chat.calls != 0 {
		t.Fatal("dropped attachment was still sent")
	}

	conversation.SetBlobStore(blob.NewMemory())
	if _, err := conversation.SendWithReferences(v.ID, "alice", "", raw, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-chat.done:
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for the image turn")
	}

	chat.mu.Lock()
	gotText, gotImages := chat.text, chat.images
	chat.mu.Unlock()
	if gotText != "" {
		t.Fatalf("prompt = %q", gotText)
	}
	if len(gotImages) != 1 || !strings.HasPrefix(gotImages[0].Ref, "blob:") || gotImages[0].Data != "" || gotImages[0].Name != "shot.png" || gotImages[0].MimeType != "image/png" {
		t.Fatalf("chat images = %+v", gotImages)
	}

	msgs, err := conversation.Messages(v.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var stored conversationschema.ConversationMessage
	for _, m := range msgs {
		if m.Role == "user" {
			stored = m
		}
	}
	if stored.ID == "" || stored.Content != "" {
		t.Fatalf("user message = %+v", stored)
	}
	if len(stored.Images) != 1 || stored.Images[0].Ref != gotImages[0].Ref || stored.Images[0].Data != "" {
		t.Fatalf("stored images = %+v", stored.Images)
	}
	var row conversationschema.ConversationMessage
	if err := db.First(&row, "id = ?", stored.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(row.Images) != 1 || row.Images[0].Data != "" || row.Images[0].Ref != gotImages[0].Ref {
		t.Fatalf("db images = %+v", row.Images)
	}
	waitFor(t, "completed image turn", conversation.findQueue(v.ID).Idle)
	if _, err := conversation.Close(ctx, v.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	ref := blob.Ref(row.Images[0].Ref)
	if reader, _, err := conversation.blobs.Open(ctx, ref); err != nil {
		t.Fatal("closing the chat discarded its file", err)
	} else {
		_ = reader.Close()
	}
	if err := conversation.Delete(ctx, v.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if reader, _, err := conversation.blobs.Open(ctx, ref); err == nil {
		_ = reader.Close()
		t.Fatal("orphaned attachment")
	}
}

func counts(t *testing.T, db *gorm.DB) (sessions, sandboxes int64) {
	t.Helper()
	if err := db.Model(&conversationschema.Conversation{}).Count(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&sandboxschema.Sandbox{}).Count(&sandboxes).Error; err != nil {
		t.Fatal(err)
	}
	return sessions, sandboxes
}

func conversationFixtureAgentCatalog(service *Service) *agentcatalog.Service {
	return service.agents.(*agentcatalog.Service)
}
