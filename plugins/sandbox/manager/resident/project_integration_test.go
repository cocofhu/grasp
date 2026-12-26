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
	"path/filepath"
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

// ProjectIntegration starts two real CLI providers through a dedicated Docker
// gateway. Git and model responses are hosted locally and carry no user data.
func TestProjectIntegration(t *testing.T) {
	if os.Getenv("GRASP_PROJECT_E2E") != "1" || os.Getenv("GRASP_LIVE_RUNNER") == "" {
		t.Skip("set GRASP_PROJECT_E2E=1, GRASP_LIVE_RUNNER, GRASP_RUNNER_SECRET, GRASP_LINK_TLS_ADDR, GRASP_LINK_TLS_DIR and GRASP_RUNTIME_BUNDLE")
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
		svc := New(sandboxtest.ResidentStores(db), manager, agents, nil, opts, nil)
		svc.SetBackupStore(store)
		fs := projects.New(db, repos, svc.AcquireProject, nil)
		svc.SetProjectValidator(fs.Validate)
		return svc, fs
	}
	svc, fs := open()
	id, loc := createNestedWorkspace(t, ctx, svc, fs, manager)
	chat := func(name string, backend clicatalog.Backend) conversationschema.Conversation {
		agent := agentapi.Agent{Name: name, AcpBackend: backend, ModelBinding: sandboxtest.FixtureModelBinding()}
		if err := agents.Save(agent); err != nil {
			t.Fatal(err)
		}
		c := conversationschema.Conversation{ID: uuid.NewString(), UserID: "alice", SandboxID: id, AgentName: name, ProjectID: loc.ProjectID, SpaceID: loc.SpaceID, WorkDir: loc.Dir, Status: sessionstate.Running, ChatID: uuid.NewString(), ToolToken: uuid.NewString()}
		if err := db.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.BindChat(ctx, fixtureBinding(&c), agent, ""); err != nil {
			t.Fatalf("bind %s: %v", name, err)
		}
		return c
	}
	a, b := chat("writer", clicatalog.BackendCodex), chat("reviewer", clicatalog.BackendOpenCode)
	verifySharedCheckout(t, ctx, svc, a, b)
	svc.disconnectSessions(id)
	svc, _ = open()
	var replay strings.Builder
	agent := agentapi.Agent{Name: b.AgentName, AcpBackend: clicatalog.BackendOpenCode, ModelBinding: sandboxtest.FixtureModelBinding()}
	_, err = svc.ResumeTurn(gateway.WithExecution(ctx, "continue", 3), fixtureBinding(&b), agent, "continue", nil, func(raw json.RawMessage) { replay.Write(raw) })
	if err != nil || !strings.Contains(replay.String(), "verified-continue") || strings.Contains(replay.String(), "verified-read") {
		t.Fatalf("replay after server restart did not recover the exact operation: %v", err)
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

func verifySharedCheckout(t *testing.T, ctx context.Context, svc *Service, a, b conversationschema.Conversation) {
	t.Helper()
	turn := func(c conversationschema.Conversation, step string) error {
		var events strings.Builder
		_, _, err := svc.RunChat(gateway.WithExecution(ctx, step, map[string]int64{"write": 1, "read": 1, "continue": 2}[step]), fixtureBinding(&c), "[GRASP_MOCK run=workspaces turn="+step+"] Verify this directory.", nil, nil, func(raw json.RawMessage) { events.Write(raw) })
		if err != nil {
			return err
		}
		if !strings.Contains(events.String(), "verified-"+step) {
			return fmt.Errorf("missing expected reply for %s", step)
		}
		return nil
	}
	out := make(chan error, 2)
	go func() { out <- turn(a, "write") }()
	go func() { out <- turn(b, "read") }()
	if err := errors.Join(<-out, <-out); err != nil {
		t.Fatal(err)
	}
	if err := svc.CloseChat(ctx, fixtureBinding(&a)); err != nil {
		t.Fatal(err)
	}
	if err := turn(b, "continue"); err != nil {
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
	if content, err := sb.ReadFile(ctx, "web/tracked"); err != nil || strings.TrimSpace(string(content)) != "base" {
		t.Fatal("modified parent checkout")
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
	gw, err := gateway.NewConfiguredGatewayClient(settings.SandboxConfig{Runners: []settings.RunnerConfig{{ID: "local", ControlURL: os.Getenv("GRASP_LIVE_RUNNER"), APIKeyEnv: "GRASP_RUNNER_SECRET"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	parent := &http.Server{}
	t.Cleanup(func() { _ = parent.Shutdown(context.Background()) })
	if err := gw.ServeMachineTLS(parent, os.Getenv("GRASP_LINK_TLS_ADDR"), os.Getenv("GRASP_LINK_TLS_DIR")); err != nil {
		t.Fatal(err)
	}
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
