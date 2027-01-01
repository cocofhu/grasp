package resident

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type integrationRepos map[string]*repositoryapi.Repository

func (p integrationRepos) Get(id string) (*repositoryapi.Repository, error) {
	if repository := p[id]; repository != nil {
		return repository, nil
	}
	return nil, errors.New("unknown repository")
}

func (p integrationRepos) PublishReferences(ctx context.Context, _ []string, publish func(context.Context) error) error {
	return publish(ctx)
}

func (p integrationRepos) Snapshot(choices []reporef.RepoChoice) ([]reporef.SessionRepo, error) {
	repos := make([]reporef.SessionRepo, len(choices))
	for i, c := range choices {
		r, err := p.Get(c.RepositoryID)
		if err != nil {
			return nil, err
		}
		repos[i] = reporef.SessionRepo{Position: i, RepositoryID: r.ID, Name: r.Name, RepoURL: r.RepoURL, RepoDirName: r.RepoDirName, Branch: "main"}
	}
	return repos, nil
}

type emptyProjectSessions struct{}

func (emptyProjectSessions) OtherProjectSessions(context.Context, string, string) (int, error) {
	return 0, nil
}

func (emptyProjectSessions) PreviewWorkspaceSessions(context.Context, string, string, projectapi.RemovalScope) ([]projectapi.RemovalSession, error) {
	return nil, nil
}

func (emptyProjectSessions) CheckWorkspaceSessions(context.Context, string, string, projectapi.RemovalScope) error {
	return nil
}

func (emptyProjectSessions) CloseWorkspaceSessions(_ context.Context, _, _ string, _ projectapi.RemovalScope, ids []string) error {
	if ids == nil || len(ids) != 0 {
		return errors.New("expected an empty session batch")
	}
	return nil
}

func (emptyProjectSessions) RetireWorkspaceSessions(context.Context, string, string, projectapi.RemovalScope, bool) error {
	return nil
}

func (f *stopFixture) projectForDeletion(t *testing.T) (*projects.Service, projectapi.Project, string) {
	t.Helper()
	fs := projects.New(f.db, nil, nil, nil)
	t.Cleanup(fs.Stop)
	fs.SetWorkspaceSessions(emptyProjectSessions{})
	fs.SetLifecycle(f.sbx.InspectProject, f.sbx.ApplyProject, func(context.Context, string, []string, bool) error { return nil })
	p, err := fs.CreateProject(t.Context(), "alice", projectapi.ProjectInput{Name: "shop", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	row := f.recovery(t)
	row.ProjectID = p.ID
	if err := f.db.Save(row).Error; err != nil {
		t.Fatal(err)
	}
	return fs, p, row.Name
}

func TestProjectDeleteLinkedWorktree(t *testing.T) {
	t.Run("clean", func(t *testing.T) { checkDeleteLinkedWorktree(t, false) })
	t.Run("changed", func(t *testing.T) { checkDeleteLinkedWorktree(t, true) })
}

func checkDeleteLinkedWorktree(t *testing.T, changed bool) {
	ctx := t.Context()
	f := newStopFixture(t)
	fs, p, guest := f.projectForDeletion(t)
	live, _, draft := f.installArchiveGuest(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	source := filepath.Join(filepath.Dir(live), "source", "demo")
	tree := filepath.Join(live, filepath.Dir(draft), "demo")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = source
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	git("init", "-b", "main")
	write(filepath.Join(source, "tracked"), "base")
	git("add", "tracked")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-m", "base")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("worktree", "add", "-b", "topic", tree)
	tracked := filepath.Join(tree, "tracked")
	index := filepath.Join(source, ".git", "worktrees", "demo", "index")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	// Force a stat refresh even on Git versions without the FSMN rewrite.
	if err := os.Chtimes(tracked, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	preview := func(warnings ...string) projectstate.LifecycleRequest {
		t.Helper()
		in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Cascade: true}
		v, err := fs.Lifecycle(ctx, "alice", p.ID, "", in)
		if err != nil || !v.Running || len(v.Blockers) > 0 || !slices.Equal(v.Warnings, warnings) || v.Confirmation == "" {
			t.Fatal(v, err)
		}
		in.Name, in.Confirmation, in.Expires = p.Name, v.Confirmation, v.Expires
		return in
	}
	first := preview()
	preview()
	if changed {
		write(filepath.Join(live, draft), "outside the checkout")
		write(tracked, "local edit")
		preview("changes")
		write(tracked, "base")
		git("update-ref", "-d", "refs/remotes/origin/main")
		preview("changes")
		f.fg.Activity = func() (gateway.GuestActivity, error) { return gateway.GuestActivity{Background: true}, nil }
		preview("runtime", "changes")
		write(tracked, "edited again after preview")
	}
	after, err := os.Stat(index)
	if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("preflight rewrote the linked worktree index", err)
	}
	done, err := fs.Lifecycle(ctx, "alice", p.ID, "", first)
	if err != nil || !done.Complete || done.Direct || f.fg.Has(guest) {
		t.Fatal("checkout rejected the original confirmation", done, err)
	}
}

// ProjectIntegration starts two real CLI providers through a dedicated Docker
// gateway. Git and model responses are hosted locally and carry no user data.
func TestProjectIntegration(t *testing.T) {
	if os.Getenv("GRASP_PROJECT_E2E") != "1" || os.Getenv("GRASP_LIVE_GATEWAY") == "" {
		t.Skip("set GRASP_PROJECT_E2E=1, GRASP_LIVE_GATEWAY, GRASP_GATEWAY_SECRET, and GRASP_RUNTIME_BUNDLE")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	db := newTestDB(t)
	manager, repos := projectGateway(t, db)
	modelURL := projectModel(t)
	agents := agentcatalogtest.New(t.TempDir())
	opts := Options{Env: map[string]string{"SKIP_INNER_DOCKER": "1", "OPENCODE_DISABLE_MODELS_FETCH": "true", "OPENCODE_DISABLE_AUTOUPDATE": "true"}, ModelBinding: func(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		r, err := sandboxtest.ResolveFixtureModel(backend, binding)
		if err != nil {
			return modelrouting.Resolved{}, err
		}
		r.Connection.BaseURL = modelURL
		r.Secret = "fixture-" + backend
		r.Connection.Models[0].ID = "gpt-5"
		r.Connection.Models[0].Capabilities.ToolCalls = new(true)
		r.Binding.ModelID = "gpt-5"
		return r, nil
	}}
	store, err := databasetest.NewBucket(t.TempDir(), 100<<20)
	if err != nil {
		t.Fatal(err)
	}
	open := func() (*Service, *projects.Service) {
		svc := New(sandboxtest.ResidentStores(db), manager, nil, opts, nil)
		svc.SetBackupStore(store)
		fs := projects.New(db, repos, svc.AcquireProject, nil)
		svc.SetProjectValidator(fs.Validate)
		return svc, fs
	}
	svc, fs := open()
	id, loc := createNestedWorkspace(t, ctx, svc, fs, manager)
	chat := func(agent agentapi.Agent) conversationschema.Conversation {
		t.Helper()
		if err := agents.Save(agent); err != nil {
			t.Fatal(err)
		}
		c := conversationschema.Conversation{ID: uuid.NewString(), UserID: "alice", SandboxID: id, AgentName: agent.Name, ProjectID: loc.ProjectID, SpaceID: loc.SpaceID, WorkDir: loc.Dir, Status: sessionstate.Running, ChatID: uuid.NewString()}
		if err := db.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.BindChat(ctx, fixtureBinding(&c), agent, ""); err != nil {
			t.Fatalf("bind %s: %v", agent.Name, err)
		}
		return c
	}
	writer := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCodex, ModelBinding: sandboxtest.FixtureModelBinding()}
	reviewer := agentapi.Agent{Name: "reviewer", AcpBackend: clicatalog.BackendOpenCode, ModelBinding: sandboxtest.FixtureModelBinding()}
	a, b := chat(writer), chat(reviewer)
	verifySharedCheckout(t, ctx, svc, a, b, writer, reviewer)
	generation := svc.SessionClient(b.ID).WorkerGeneration()
	svc.disconnectSessions(id)
	svc, _ = open()
	recovery := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, generation), "continue", 3)
	var replay projectTurnEvents
	_, err = svc.ResumeTurn(recovery, fixtureBinding(&b), reviewer, "continue", nil, replay.record)
	if err != nil || !replay.contains("verified-continue") || replay.contains("verified-read") {
		t.Fatalf("replay after server restart did not recover the exact operation: %v", err)
	}
	if err := replay.confirm(recovery, svc, b, reviewer, "continue"); err != nil {
		t.Fatal(err)
	}
	t.Log("fresh server recovered only the completed operation without resending")
	verifyColdProject(t, ctx, svc, id, loc, open)
}

func createNestedWorkspace(t *testing.T, ctx context.Context, svc *Service, fs *projects.Service, manager *gateway.Manager) (uint, projectapi.Location) {
	t.Helper()
	root, err := fs.CreateProject(ctx, "alice", projectapi.ProjectInput{RequestID: uuid.NewString(), Name: "shop", Repos: []reporef.RepoChoice{{RepositoryID: "web"}, {RepositoryID: "api"}}})
	if err != nil {
		t.Fatal(err)
	}
	loc, err := fs.Resolve(ctx, "alice", root.ID, root.DefaultSpaceID)
	if err != nil {
		t.Fatal(err)
	}
	id := assertConcurrentProjectStart(t, svc, root.ID, loc.Repos)
	if err := svc.WaitReady(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	row, err := svc.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.DestroyByName(context.Background(), row.Name); err != nil {
			t.Error(err)
		}
	})
	if !row.OwnedBy("alice") || row.ProjectID != root.ID {
		t.Fatal("sandbox is not bound to the expected project independently of the agent")
	}
	t.Logf("shared sandbox %s, project %s", row.Name, root.ID)
	for _, branch := range []string{"feature", "review"} {
		sp, err := fs.CreateSpace(ctx, "alice", root.ID, projectapi.SpaceInput{RequestID: uuid.NewString(), Name: branch, Branch: branch})
		if err != nil || !sp.Ready || len(sp.Repos) != 2 {
			t.Fatalf("create %s: %+v err=%v", branch, sp, err)
		}
		loc, err = fs.Resolve(ctx, "alice", root.ID, sp.ID)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("created %s at %s", branch, loc.Dir)
	}
	return id, loc
}

type projectTurnEvents []json.RawMessage

func (events *projectTurnEvents) record(raw json.RawMessage) {
	*events = append(*events, slices.Clone(raw))
}

func (events projectTurnEvents) contains(text string) bool {
	return slices.ContainsFunc(events, func(raw json.RawMessage) bool { return strings.Contains(string(raw), text) })
}

func (events projectTurnEvents) confirm(ctx context.Context, svc *Service, c conversationschema.Conversation, agent agentapi.Agent, turn string) error {
	position := gateway.FinalPosition(turn, events)
	if position == 0 {
		return fmt.Errorf("%s: missing completion event", turn)
	}
	return svc.ConfirmTurn(ctx, fixtureBinding(&c), agent, "reply:"+turn, position)
}

func verifySharedCheckout(t *testing.T, ctx context.Context, svc *Service, a, b conversationschema.Conversation, writer, reviewer agentapi.Agent) {
	t.Helper()
	turn := func(c conversationschema.Conversation, agent agentapi.Agent, step string, epoch int64) error {
		turnCtx := gateway.WithExecution(gateway.WithWorkerGeneration(ctx, svc.SessionClient(c.ID).WorkerGeneration()), step, epoch)
		var events projectTurnEvents
		_, _, err := svc.RunChat(turnCtx, fixtureBinding(&c), "[GRASP_MOCK run=workspaces turn="+step+"] Verify this directory.", nil, nil, events.record)
		if err != nil {
			return err
		}
		if !events.contains("verified-" + step) {
			return fmt.Errorf("missing expected reply for %s", step)
		}
		if step == "continue" {
			// Simulate a restart after completion but before the final receipt.
			return nil
		}
		return events.confirm(turnCtx, svc, c, agent, step)
	}
	out := make(chan error, 2)
	go func() { out <- turn(a, writer, "write", 1) }()
	go func() { out <- turn(b, reviewer, "read", 1) }()
	if err := errors.Join(<-out, <-out); err != nil {
		t.Fatal(err)
	}
	if err := svc.CloseChat(ctx, fixtureBinding(&a)); err != nil {
		t.Fatal(err)
	}
	// Confirmation releases the operation stream. Prepare the next turn.
	if _, err := svc.BindChat(ctx, fixtureBinding(&b), reviewer, ""); err != nil {
		t.Fatal(err)
	}
	if err := turn(b, reviewer, "continue", 2); err != nil {
		t.Fatal(err)
	}
	t.Log("concurrent writers both saw the other CLI's uncommitted changes, reviewer continued after closing writer")
}

func verifyColdProject(t *testing.T, ctx context.Context, svc *Service, id uint, loc projectapi.Location, open func() (*Service, *projects.Service)) {
	t.Helper()
	if err := svc.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	svc, fs := open()
	if err := svc.Wake(ctx, id); err != nil {
		t.Fatal(err)
	}
	sb, err := svc.AttachResident(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.Validate(ctx, "alice", loc.ProjectID, sb); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"web/tracked": "writer", "api/untracked": "reviewer", "api/continued": "ok"} {
		content, err := sb.ReadFile(ctx, loc.Dir+"/"+rel)
		if err != nil || strings.TrimSpace(string(content)) != want {
			t.Fatalf("%s after recovery: %q %v", rel, content, err)
		}
	}
	parent := path.Join(path.Dir(sb.WorkspaceDir), "source", "web", "tracked")
	if content, err := sb.ReadFile(ctx, parent); err != nil || strings.TrimSpace(string(content)) != "base" {
		t.Fatalf("parent checkout after recovery: %q %v", content, err)
	}
	t.Log("cold restore validated all Git identities, worktree paths, tracked edits and untracked files")
}

func assertConcurrentProjectStart(t *testing.T, svc *Service, projectID string, repos []reporef.SessionRepo) uint {
	t.Helper()
	var wg sync.WaitGroup
	var ids [2]uint
	for i := range ids {
		wg.Go(func() {
			row, err := svc.ProjectSandbox(t.Context(), "alice", projectID, repos)
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = row.ID
		})
	}
	wg.Wait()
	if ids[0] == 0 || ids[0] != ids[1] {
		t.Fatalf("multiple allocations: %v", ids)
	}
	return ids[0]
}

func projectGateway(t *testing.T, db *gorm.DB) (*gateway.Manager, integrationRepos) {
	t.Helper()
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	advertise := fmt.Sprintf("http://host.docker.internal:%d", ln.Addr().(*net.TCPAddr).Port)
	base := t.TempDir()
	repos := integrationRepos{}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + base, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	for _, name := range []string{"web", "api"} {
		git(base, "init", "-b", "main", name)
		src := filepath.Join(base, name)
		if err := os.WriteFile(filepath.Join(src, "tracked"), []byte("base"), 0600); err != nil {
			t.Fatal(err)
		}
		git(src, "add", "tracked")
		git(src, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.org", "commit", "-m", "initial")
		git(base, "clone", "--bare", name, name+".git")
		git(filepath.Join(base, name+".git"), "update-server-info")
		repos[name] = &repositoryapi.Repository{ID: name, Name: name, RepoDirName: name, DefaultBranch: "main", RepoURL: advertise + "/" + name + ".git"}
	}
	inject := sandboxrecords.NewBundles(db, databasetest.S3Bucket(t))
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(base)))
	reader, err := net.Listen("tcp", os.Getenv("GRASP_LIVE_INJECT_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: gateway.BundleHandler{Store: inject}, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = backend.Serve(reader) }()
	t.Cleanup(func() { _ = backend.Close() })
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	gw, err := gateway.NewConfiguredGatewayClient(settings.SandboxConfig{Pools: []settings.PoolConfig{{ID: "local", ControlURL: os.Getenv("GRASP_LIVE_GATEWAY"), APIKeyEnv: "GRASP_GATEWAY_SECRET"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	ctxReady, cancelReady := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancelReady()
	if err := gw.WaitTransportReady(ctxReady); err != nil {
		t.Fatal(err)
	}
	mgr := gateway.NewManager(gw, gateway.ManagerOptions{InstallationID: uuid.NewString(), InjectStore: inject, Runtime: gateway.NewRuntimeBundle(os.Getenv("GRASP_RUNTIME_BUNDLE"))})
	return mgr, repos
}

func projectModel(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	scenario := filepath.Join(dir, "scenario.json")
	if err := os.WriteFile(scenario, []byte(`{
	"id":"workspaces","turns":[
	{"id":"write","actions":[{"kind":"shell","command":"printf writer > web/tracked; for i in $(seq 1 50); do test -f api/untracked && break; sleep 0.2; done; cat api/untracked","expect":["reviewer"]}],"reply":"verified-write"},
	{"id":"read","actions":[{"kind":"shell","command":"printf reviewer > api/untracked; for i in $(seq 1 50); do grep -q writer web/tracked && break; sleep 0.2; done; cat web/tracked","expect":["writer"]}],"reply":"verified-read"},
	{"id":"continue","actions":[{"kind":"shell","command":"printf ok > api/continued; cat web/tracked","expect":["writer"]}],"reply":"verified-continue"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	model := exec.CommandContext(t.Context(), "node", "../../../../sandbox-gateway/scripts/mock-agent-model.mjs", "--listen", "0.0.0.0", "--scenario-file", scenario)
	model.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
	out, err := model.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	model.Stderr = os.Stderr
	if err := model.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = model.Process.Kill(); _ = model.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return "http://host.docker.internal:" + strings.TrimSpace(strings.TrimPrefix(line, "MOCK_AGENT_PORT=")) + "/v1"
}
