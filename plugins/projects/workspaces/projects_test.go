package projects_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	projectschema "github.com/cocofhu/grasp/plugins/projects/workspaces/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

type repositories map[string]*repositoryapi.Repository

func (p repositories) Get(id string) (*repositoryapi.Repository, error) {
	if repository := p[id]; repository != nil {
		return repository, nil
	}
	return nil, apperr.New(http.StatusNotFound, projectscodes.RepositoryNotFound, "test repository missing", nil)
}

func (p repositories) PublishReferences(ctx context.Context, _ []string, publish func(context.Context) error) error {
	return publish(ctx)
}

func (p repositories) Snapshot(in []reporef.RepoChoice) ([]reporef.SessionRepo, error) {
	repos := make([]reporef.SessionRepo, len(in))
	for i, c := range in {
		entry, err := p.Get(c.RepositoryID)
		if err != nil {
			return nil, err
		}
		branch := c.Branch
		if branch == "" {
			branch = entry.DefaultBranch
		}
		repos[i] = reporef.SessionRepo{Position: i, RepositoryID: entry.ID, Name: entry.Name, RepoURL: entry.RepoURL,
			RepoDirName: entry.RepoDirName, Branch: branch}
	}
	return repos, nil
}

func projectDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "projects.db")+"?_busy_timeout=5000&_journal_mode=WAL"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(projectschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	return db
}

func status(t *testing.T, err error, expected int) {
	t.Helper()
	var failure *apperr.Error
	if !errors.As(err, &failure) || failure.Status != expected {
		t.Fatalf("expected %d, got %v", expected, err)
	}
}

func TestExplicitProjectCreationAndIsolation(t *testing.T) {
	db := projectDB(t)
	svc := projects.New(db, nil, nil, nil)
	for range 2 {
		list, err := svc.List(t.Context(), "a")
		if err != nil || list == nil || len(list) != 0 {
			t.Fatalf("expected empty project list: %+v, %v", list, err)
		}
		_, err = svc.Resolve(t.Context(), "a", "", "")
		status(t, err, http.StatusBadRequest)
	}
	in := api.ProjectInput{Name: "Notes", RequestID: uuid.NewString()}
	const count = 12
	locs := make([]api.Location, count)
	var wg sync.WaitGroup
	for i := range locs {
		wg.Go(func() {
			service := projects.New(db, nil, nil, nil)
			project, err := service.CreateProject(t.Context(), "a", in)
			if err != nil {
				t.Errorf("create: %v", err)
				return
			}
			v, err := service.Resolve(t.Context(), "a", project.ID, "")
			if err != nil {
				t.Errorf("first use: %v", err)
			}
			locs[i] = v
		})
	}
	wg.Wait()
	for _, loc := range locs {
		if loc.ProjectID == "" || loc.ProjectID != locs[0].ProjectID || loc.SpaceID != locs[0].SpaceID ||
			!loc.Ready || loc.Dir != "." || len(loc.Repos) != 0 {
			t.Fatalf("workspace %+v", loc)
		}
	}
	list, err := svc.List(t.Context(), "a")
	if err != nil || len(list) != 1 || list[0].ID != locs[0].ProjectID || list[0].Name != in.Name || len(list[0].Spaces) != 1 {
		t.Fatalf("list: %+v, %v", list, err)
	}
	_, err = svc.Resolve(t.Context(), "b", locs[0].ProjectID, "")
	status(t, err, http.StatusNotFound)
	_, err = svc.Resolve(t.Context(), "b", "", locs[0].SpaceID)
	status(t, err, http.StatusBadRequest)
	_, err = svc.Resolve(t.Context(), "a", "", locs[0].SpaceID)
	status(t, err, http.StatusBadRequest)
	list, err = svc.List(t.Context(), "b")
	if err != nil || len(list) != 0 {
		t.Fatalf("unexpected projects after rejected requests: %+v, %v", list, err)
	}
	_, err = svc.List(t.Context(), "")
	status(t, err, http.StatusUnauthorized)
}

func httpHandler(s *projects.Service) *gin.Engine {
	router := gin.New()
	s.Register(router.Group("/api"), func(c *gin.Context) (string, bool) { user := c.GetHeader("Test-User"); return user, user != "" }, func(c *gin.Context, err error) {
		var failure *apperr.Error
		if !errors.As(err, &failure) {
			c.Status(500)
			return
		}
		c.String(failure.Status, "%s", failure.Code)
	})
	return router
}

func request(t *testing.T, r http.Handler, user, method, path string, in any, code int, dst any) {
	t.Helper()
	var data []byte
	if raw, ok := in.(string); ok {
		data = []byte(raw)
	} else if in != nil {
		var err error
		data, err = json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(data))
	req.Header.Set("Test-User", user)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != code {
		t.Fatalf("%s %s got %d, expected %d: %s", method, path, w.Code, code, w.Body.String())
	}
	if dst != nil && code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
			t.Fatalf("response %s: %v", w.Body.String(), err)
		}
	}
}

func TestProjectHTTPGuardsAndIdempotency(t *testing.T) {
	svc := projects.New(projectDB(t), repositories{"unsafe": {ID: "unsafe", RepoDirName: "../bad"}}, nil, nil)
	r := httpHandler(svc)
	request(t, r, "", "GET", "/projects", nil, 401, nil)
	var list struct{ Projects []api.Project }
	request(t, r, "alice", "GET", "/projects", nil, 200, &list)
	if list.Projects == nil || len(list.Projects) != 0 {
		t.Fatalf("list %+v", list)
	}
	in := api.ProjectInput{Name: "Docs", RequestID: uuid.NewString()}
	var a, b api.Project
	request(t, r, "alice", "POST", "/projects", in, 200, &a)
	request(t, r, "alice", "POST", "/projects", in, 200, &b)
	if a.ID == "" || a.ID != b.ID || a.DefaultSpaceID != b.DefaultSpaceID {
		t.Fatalf("duplicate request: %+v / %+v", a, b)
	}
	var other api.Project
	request(t, r, "alice", "POST", "/projects", api.ProjectInput{Name: "Shop", RequestID: uuid.NewString()}, 200, &other)
	request(t, r, "alice", "GET", "/projects", nil, 200, &list)
	if len(list.Projects) != 2 || list.Projects[0].ID != other.ID || list.Projects[1].ID != a.ID {
		t.Fatalf("expected only explicitly created projects, newest first: %+v", list)
	}
	request(t, r, "bob", "POST", "/projects/"+a.ID+"/spaces", api.SpaceInput{Name: "bad", RequestID: uuid.NewString()}, 404, nil)
	for _, key := range []string{"parentId", "sourceSpaceId"} {
		request(t, r, "alice", "POST", "/projects/"+a.ID+"/spaces", map[string]any{"name": "bad", key: a.DefaultSpaceID, "requestId": uuid.NewString()}, 400, nil)
	}
	_, err := svc.CreateSpace(t.Context(), "alice", a.ID, api.SpaceInput{Name: "wrong project", SourceSpaceID: other.DefaultSpaceID, RequestID: uuid.NewString()})
	status(t, err, 404)
	request(t, r, "alice", "DELETE", "/projects/"+a.ID, nil, 404, nil)
	request(t, r, "alice", "DELETE", "/projects/"+a.ID+"/spaces/"+a.DefaultSpaceID, nil, 404, nil)
	in.Name = "other"
	request(t, r, "alice", "POST", "/projects", in, 409, nil)
	in.RequestID = uuid.NewString()
	in.Repos = []reporef.RepoChoice{{RepositoryID: "unsafe"}}
	request(t, r, "alice", "POST", "/projects", in, 400, nil)
	for _, body := range []string{"null", "{}", "{", "{}{}", "{\"owner\":\"bob\"}", "{\"directory\":\"..\"}"} {
		request(t, r, "alice", "POST", "/projects", body, 400, nil)
	}
}

type fixture struct {
	commands     sandboxtest.Commands
	t            *testing.T
	db           *gorm.DB
	workspace    string
	config       string
	sb           *gateway.Sandbox
	repositories repositories
	acquire      api.Acquire
	service      *projects.Service
	router       *gin.Engine
	root         api.Project
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newFixture(t *testing.T, initial ...string) *fixture {
	t.Helper()
	return newFixtureWithDB(t, projectDB(t), initial...)
}

func newFixtureWithDB(t *testing.T, db *gorm.DB, initial ...string) *fixture {
	t.Helper()
	f := newProjectFixture(t, db)
	in := api.ProjectInput{Name: "Shop", RequestID: uuid.NewString()}
	for _, name := range initial {
		in.Repos = append(in.Repos, reporef.RepoChoice{RepositoryID: name})
	}
	request(t, f.router, "alice", "POST", "/projects", in, 200, &f.root)
	if len(f.root.Spaces) != 1 || !f.root.Spaces[0].Ready || len(f.root.Spaces[0].Repos) != len(initial) {
		t.Fatalf("root checkout: %+v", f.root)
	}
	return f
}

func newProjectFixture(t *testing.T, db *gorm.DB) *fixture {
	t.Helper()
	f := &fixture{t: t, db: db, workspace: filepath.Join(t.TempDir(), "workspace"), config: filepath.Join(t.TempDir(), "gitconfig"), repositories: repositories{}}
	for _, dir := range []string{f.workspace, f.source()} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.sb = &gateway.Sandbox{Executor: f.commands.Run, WorkspaceDir: f.workspace}
	write(t, f.config, "[user]\n\tname = test\n\temail = test@example.invalid\n")
	// Use actual git and the embedded transport script, with all network and
	// user-level Git configuration redirected to disposable local repositories.
	for _, name := range []string{"web", "api", "extra"} {
		remote := t.TempDir()
		f.git(remote, "init", "-b", "main")
		write(t, filepath.Join(remote, "price.txt"), "100\n")
		write(t, filepath.Join(remote, ".gitignore"), ".env\n")
		f.git(remote, "add", ".")
		f.git(remote, "commit", "-m", "base")
		f.git(remote, "branch", "release")
		url := fmt.Sprintf("https://example.invalid/%s.git", name)
		f.git(remote, "config", "--global", "url."+remote+".insteadOf", url)
		f.repositories[name] = &repositoryapi.Repository{ID: name, Name: name, RepoDirName: name, RepoURL: url, DefaultBranch: "main",
			CommitName: "Tester", CommitEmail: "tester@example.invalid"}
	}
	t.Cleanup(f.commands.Set(func(ctx context.Context, command string, stdin io.Reader) ([]byte, error) {
		if !strings.Contains(command, "python3") {
			return nil, fmt.Errorf("unexpected command %s", command)
		}
		cmd := exec.CommandContext(ctx, "python3", "-s")
		cmd.Stdin = stdin
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
		return cmd.CombinedOutput()
	}))
	f.acquire = func(_ context.Context, user, project string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
		if user != "alice" || project == "" || f.root.ID != "" && project != f.root.ID {
			return nil, nil, fmt.Errorf("unexpected acquire %s %s", project, user)
		}
		if f.root.ID == "" && len(repos) != 0 || f.root.ID != "" && f.root.Spaces[0].Ready && len(repos) != len(f.root.Spaces[0].Repos) {
			return nil, nil, fmt.Errorf("unexpected bootstrap selection: %v", repos)
		}
		return f.sb, func() {}, nil
	}
	f.service = projects.New(f.db, f.repositories, f.acquire, nil)
	t.Cleanup(f.service.Stop)
	f.router = httpHandler(f.service)
	return f
}

func (f *fixture) spaces() string { return "/projects/" + f.root.ID + "/spaces" }
func (f *fixture) source() string { return filepath.Join(filepath.Dir(f.workspace), "source") }
func (f *fixture) path(spaceID string, names ...string) string {
	f.t.Helper()
	loc, err := f.service.Resolve(f.t.Context(), "alice", f.root.ID, spaceID)
	if err != nil {
		f.t.Fatal(err)
	}
	return filepath.Join(workspaceapi.GuestDir(f.workspace, loc.Dir), filepath.Join(names...))
}

func (f *fixture) create(in api.SpaceInput) api.Space {
	f.t.Helper()
	if in.RequestID == "" {
		in.RequestID = uuid.NewString()
	}
	var sp api.Space
	if in.SourceSpaceID == "" {
		request(f.t, f.router, "alice", "POST", f.spaces(), in, 200, &sp)
	} else {
		var err error
		sp, err = f.service.CreateSpace(f.t.Context(), "alice", f.root.ID, in)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	if sp.TaskID == "" || sp.TaskID == sp.ID || (sp.SourceSpaceID != "") != in.Isolated {
		f.t.Fatalf("new workspace outside project root: %+v", sp)
	}
	return sp
}

func TestMultiRepositoryPartialRecovery(t *testing.T) {
	f := newFixture(t, "web", "api")
	ctx := t.Context()
	web := filepath.Join(f.source(), "web")
	f.git(web, "switch", "-c", "feature")
	write(t, filepath.Join(web, "price.txt"), "101\n")
	f.git(web, "commit", "-am", "feature")
	write(t, filepath.Join(web, "price.txt"), "102\n")
	write(t, filepath.Join(web, "untracked"), "local")
	write(t, filepath.Join(web, ".env"), "local")
	f.git(filepath.Join(f.source(), "api"), "branch", "test/coupon")
	in := api.SpaceInput{Name: "QA", RequestID: uuid.NewString(), Branch: "test/coupon",
		Repos: []api.Pick{{RepositoryID: "web", BaseRef: "feature"}, {RepositoryID: "api", BaseRef: "release"}}}
	child := f.create(in)
	if child.Ready || !child.Repos[0].Ready || child.Repos[1].Error != "branchConflict" || !child.Repos[0].SkippedChanges || len(child.Repos[0].SkippedFiles) != 2 {
		t.Fatalf("partial: %+v", child)
	}
	if loc, err := f.service.Resolve(ctx, "alice", f.root.ID, child.ID); err != nil || loc.Ready {
		t.Fatalf("resolve partial %+v %v", loc, err)
	}
	created := f.path(child.ID, "web")
	if read(t, filepath.Join(created, "price.txt")) != "101\n" {
		t.Fatal("dirty file copied")
	}
	for _, name := range []string{"untracked", ".env"} {
		if _, err := os.Stat(filepath.Join(created, name)); !os.IsNotExist(err) {
			t.Fatal("unexpected child file", name)
		}
	}
	write(t, filepath.Join(created, "keep"), "already edited")
	repeated := f.create(in)
	if repeated.ID != child.ID || repeated.Ready {
		t.Fatalf("duplicate request %+v", repeated)
	}
	in.Name = "changed"
	request(t, f.router, "alice", "POST", f.spaces(), in, 409, nil)
	in.RequestID = uuid.NewString()
	request(t, f.router, "alice", "POST", f.spaces(), map[string]any{"name": in.Name, "requestId": in.RequestID, "parentId": child.ID}, 400, nil)
	in.SourceSpaceID = child.ID
	_, createErr := f.service.CreateSpace(ctx, "alice", f.root.ID, in)
	status(t, createErr, 409)
	retry := f.spaces() + "/" + child.ID + "/retry"
	request(t, f.router, "alice", "POST", retry, api.RetryInput{Repos: []api.RetryPick{{RepositoryID: "web", Branch: new("different")}}}, 400, nil)
	var ready api.Space
	request(t, f.router, "alice", "POST", retry, api.RetryInput{Repos: []api.RetryPick{{RepositoryID: "api", Branch: new("new-test")}}}, 200, &ready)
	if ready.ID != child.ID || !ready.Ready || ready.Repos[1].Branch != "new-test" || ready.Repos[1].BaseRef != "release" || ready.Repos[1].BaseSHA != child.Repos[1].BaseSHA || read(t, filepath.Join(created, "keep")) != "already edited" {
		t.Fatalf("retry %+v", ready)
	}
	peer := f.create(api.SpaceInput{Name: "Peer", SourceSpaceID: child.ID, Branch: "check", Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "extra"}}})
	if !peer.Ready || len(peer.Repos) != 2 || peer.Repos[1].RepositoryID != "extra" {
		t.Fatalf("peer creation %+v", peer)
	}
	if strings.HasPrefix(f.path(peer.ID), f.path(child.ID)) {
		t.Fatal("peer path nested in source workspace")
	}
	location, err := f.service.Resolve(ctx, "alice", f.root.ID, peer.ID)
	if err != nil || len(location.Repos) != 2 || len(location.SpaceRepos) != 2 {
		t.Fatalf("location %+v %v", location, err)
	}
	svc := projects.New(f.db, f.repositories, f.acquire, nil)
	if err := svc.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(t.TempDir(), "workspace")
	if err := os.Rename(f.source(), filepath.Join(filepath.Dir(moved), "source")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.workspace, moved); err != nil {
		t.Fatal(err)
	}
	f.workspace = moved
	f.sb = &gateway.Sandbox{Executor: f.commands.Run, WorkspaceDir: moved}
	if err := svc.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if got := f.git(f.path(child.ID, "web"), "status", "--porcelain"); !strings.Contains(got, "?? keep") {
		t.Fatalf("lost local edits: %s", got)
	}
	if got := f.git(f.path(peer.ID, "extra"), "branch", "--show-current"); got != "check" {
		t.Fatalf("branch %q", got)
	}
	if read(t, f.path(f.root.DefaultSpaceID, "web", "price.txt")) != "102\n" {
		t.Fatal("lost parent edit")
	}
	f.git(f.path(child.ID, "web"), "switch", "-c", "unexpected")
	if err := svc.Validate(ctx, "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("accepted unrelated branch")
	}
}

func (f *fixture) commit(space, repository, price string) string {
	f.t.Helper()
	repo := f.path(space, repository)
	write(f.t, filepath.Join(repo, "price.txt"), price+"\n")
	f.git(repo, "commit", "-am", "update")
	return f.git(repo, "rev-parse", "HEAD")
}

func (f *fixture) review(child api.Space, name string) api.Review {
	f.t.Helper()
	var review api.Review
	request(f.t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/review",
		api.ReviewInput{RepositoryID: name, TargetID: f.root.DefaultSpaceID}, 200, &review)
	return review
}

func (f *fixture) merge(child api.Space, review api.Review, code int) api.MergeResult {
	f.t.Helper()
	var result api.MergeResult
	request(f.t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/merge",
		api.MergeInput{ReviewInput: review.ReviewInput, HeadSHA: review.HeadSHA, TargetSHA: review.TargetSHA,
			Branch: review.Branch, TargetBranch: review.TargetBranch}, code, &result)
	return result
}

func TestReviewAndMerge(t *testing.T) {
	f := newFixture(t, "web", "api")
	child := f.create(api.SpaceInput{Name: "work", Branch: "work"})
	if len(child.Repos) != 2 || !child.Ready {
		t.Fatalf("default selection %+v", child)
	}
	if preview := f.review(child, "web"); preview.Conflict || preview.Mergeable || preview.Diff != "" {
		t.Fatalf("unchanged tree %+v", preview)
	}
	f.commit(child.ID, "web", "110")
	f.commit(child.ID, "api", "111")
	var summary api.Review
	request(t, f.router, "alice", "POST", f.spaces()+"/"+child.ID+"/review",
		api.ReviewInput{RepositoryID: "web", TargetID: f.root.DefaultSpaceID, SummaryOnly: true}, 200, &summary)
	if !summary.SummaryOnly || !summary.Mergeable || summary.Diff != "" || summary.Conflict || summary.Truncated {
		t.Fatalf("summary should skip the patch without changing the verdict: %+v", summary)
	}
	review := f.review(child, "web")
	if !strings.Contains(review.Diff, "+110") || review.Dirty || review.TargetDirty || review.Truncated || review.TargetBranch != "main" || review.Branch != "work" || !review.Mergeable || review.Conflict {
		t.Fatalf("review %+v", review)
	}

	// A branch switch that happens to keep the same HEAD still invalidates
	// confirmation, as do edits, staging, and either side moving forward.
	f.git(f.path("", "web"), "switch", "-c", "other")
	f.merge(child, review, 409)
	f.git(f.path("", "web"), "switch", "main")
	write(t, f.path(child.ID, "web", "new"), "unsaved")
	if dirty := f.review(child, "web"); !dirty.Dirty || dirty.Mergeable {
		t.Fatal("dirty source not shown")
	}
	f.merge(child, review, 409)
	if err := os.Remove(f.path(child.ID, "web", "new")); err != nil {
		t.Fatal(err)
	}
	updated := f.commit(child.ID, "web", "120")
	f.merge(child, review, 409)
	review = f.review(child, "web")
	out := f.merge(child, review, 200)
	if !out.Merged || out.Conflict || out.SHA != updated || read(t, f.path("", "web", "price.txt")) != "120\n" ||
		read(t, f.path("", "api", "price.txt")) != "100\n" {
		t.Fatalf("merge %+v", out)
	}
	f.merge(child, review, 409)
	target := f.commit("", "api", "125")
	apiPath := f.path("", "api")
	before := f.git(apiPath, "count-objects", "-v")
	review = f.review(child, "api")
	if !review.Conflict || review.Mergeable || review.TargetDirty || review.Dirty || review.TargetSHA != target ||
		f.git(apiPath, "rev-parse", "HEAD") != target || f.git(apiPath, "count-objects", "-v") != before ||
		f.git(apiPath, "status", "--porcelain") != "" || read(t, filepath.Join(apiPath, "price.txt")) != "125\n" {
		t.Fatalf("conflict preview changed the target or reported the wrong state %+v", review)
	}
	out = f.merge(child, review, 200)
	if out.Merged || !out.Conflict || f.git(f.path(child.ID, "api"), "branch", "--show-current") != "work" ||
		read(t, f.path(child.ID, "api", "price.txt")) != "111\n" || !strings.Contains(f.git(f.path("", "api"), "status", "--porcelain"), "UU") {
		t.Fatalf("conflict result %+v", out)
	}
	f.merge(child, review, 409)
}

func TestEmptySpaceAndProjectScope(t *testing.T) {
	f := newFixture(t, "web")
	empty := f.create(api.SpaceInput{Name: "QA", Repos: []api.Pick{}})
	if !empty.Ready || empty.Repos == nil || len(empty.Repos) != 0 {
		t.Fatalf("empty %+v", empty)
	}
	if info, err := os.Stat(f.path(empty.ID)); err != nil || !info.IsDir() {
		t.Fatalf("working directory %v %v", info, err)
	}
	child := f.create(api.SpaceInput{Name: "QA", SourceSpaceID: empty.ID, Branch: "test", Repos: []api.Pick{{RepositoryID: "web"}}})
	if !child.Ready {
		t.Fatalf("reintroduced repo: %+v", child)
	}
	path := f.spaces() + "/" + child.ID
	for _, user := range []string{"alice", "bob"} {
		code := 409
		if user == "bob" {
			code = 404
		}
		request(t, f.router, user, "POST", path+"/review", api.ReviewInput{RepositoryID: "web", TargetID: empty.ID}, code, nil)
	}
	request(t, f.router, "alice", "POST", path+"/review", api.ReviewInput{RepositoryID: "web", TargetID: child.ID}, 400, nil)
	request(t, f.router, "alice", "POST", path+"/merge", api.MergeInput{}, 400, nil)
	request(t, f.router, "alice", "POST", f.spaces(), api.SpaceInput{Name: " ", RequestID: uuid.NewString()}, 400, nil)
	request(t, f.router, "alice", "POST", f.spaces(), api.SpaceInput{Name: "bad", RequestID: uuid.NewString(), Branch: "some",
		Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "web"}}}, 400, nil)
	request(t, f.router, "alice", "POST", path+"/retry", api.RetryInput{}, 200, nil)
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.path(empty.ID), f.path(empty.ID)+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("missing directory accepted")
	}
}

func TestRetryAfterUncertainDelivery(t *testing.T) {
	f := newFixture(t, "web")
	input := api.SpaceInput{Name: "work", RequestID: uuid.NewString(), Branch: "work"}
	child := f.create(input)
	if !child.Ready {
		t.Fatalf("child %+v", child)
	}
	base := child.Repos[0].BaseSHA
	web := f.path(child.ID, "web")
	f.commit(child.ID, "web", "150")
	write(t, filepath.Join(web, "local"), "unsaved")
	// Repeat the same guest operation after a lost SSH response. No work
	// tree, branch or file is replaced even if the source has moved.
	result, err := f.sb.PrepareWorktree(t.Context(), worktree.CheckoutInput{Tree: worktree.Tree{SpaceID: child.ID,
		RepoDir: "web", URL: f.repositories["web"].RepoURL, Branch: "work"}})
	if err != nil || result.Error != "" || result.BaseSHA != base || read(t, filepath.Join(web, "price.txt")) != "150\n" ||
		read(t, filepath.Join(web, "local")) != "unsaved" {
		t.Fatalf("restore receipt %+v %v", result, err)
	}
	svc := projects.New(f.db, f.repositories, nil, nil)
	unavailable, err := svc.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{Name: "later", RequestID: uuid.NewString(), Branch: "later"})
	if err != nil || unavailable.Ready || unavailable.Repos[0].Error != "unavailable" {
		t.Fatalf("failed %+v %v", unavailable, err)
	}
	retried, err := f.service.Retry(t.Context(), "alice", f.root.ID, unavailable.ID, api.RetryInput{})
	if err != nil || !retried.Ready {
		t.Fatalf("retry %+v %v", retried, err)
	}
}

func TestWorktreeGuardrails(t *testing.T) {
	f := newFixture(t, "web")
	for _, tc := range []struct{ branch, base, reason string }{
		{"--bad", "", "invalidBranch"}, {"test", "--help", "missingBase"}, {"test", "unknown", "missingBase"}, {"bad..branch", "", "invalidBranch"},
	} {
		child := f.create(api.SpaceInput{Name: "bad", Branch: tc.branch, Repos: []api.Pick{{RepositoryID: "web", BaseRef: tc.base}}})
		if child.Ready || child.Repos[0].Error != tc.reason {
			t.Fatalf("expected %s: %+v", tc.reason, child)
		}
	}
	retry := f.create(api.SpaceInput{Name: "retry", Branch: "retry", Repos: []api.Pick{{RepositoryID: "web", BaseRef: "bad"}}})
	if retry.Ready {
		t.Fatal("bad revision resolved")
	}
	var recovered api.Space
	request(t, f.router, "alice", "POST", f.spaces()+"/"+retry.ID+"/retry", api.RetryInput{
		Repos: []api.RetryPick{{RepositoryID: "web", BaseRef: new("release")}}}, 200, &recovered)
	if !recovered.Ready {
		t.Fatalf("corrected base failed %+v", recovered)
	}
	bad := filepath.Join(f.source(), "api")
	if err := os.Mkdir(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(bad, "precious"), "untouched")
	child := f.create(api.SpaceInput{Name: "unsafe", Branch: "unsafe", Repos: []api.Pick{{RepositoryID: "api"}}})
	if child.Ready || child.Repos[0].Error != "unsafeDirectory" || read(t, filepath.Join(bad, "precious")) != "untouched" {
		t.Fatalf("occupied directory %+v", child)
	}
	escape := t.TempDir()
	if err := os.Symlink(escape, filepath.Join(f.source(), "extra")); err != nil {
		t.Fatal(err)
	}
	child = f.create(api.SpaceInput{Name: "escape", Branch: "unsafe", Repos: []api.Pick{{RepositoryID: "extra"}}})
	if child.Ready || child.Repos[0].Error != "unsafeDirectory" {
		t.Fatalf("symlink accepted %+v", child)
	}
	if files, err := os.ReadDir(escape); err != nil || len(files) != 0 {
		t.Fatalf("symlink followed %v %v", files, err)
	}
	f.git(f.path("", "web"), "remote", "set-url", "origin", "https://example.invalid/wrong.git")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("foreign clone not detected")
	}
}

func TestCreateSpaceConcurrentConfirmation(t *testing.T) {
	f := newFixture(t, "web")
	in := api.SpaceInput{Name: "concurrent", RequestID: uuid.NewString(), Branch: "test"}
	var wg sync.WaitGroup
	var results [4]api.Space
	for i := range results {
		wg.Go(func() {
			sp, err := f.service.CreateSpace(t.Context(), "alice", f.root.ID, in)
			if err != nil {
				t.Errorf("create %v", err)
			}
			results[i] = sp
		})
	}
	wg.Wait()
	for _, sp := range results {
		if !sp.Ready || sp.ID != results[0].ID {
			t.Fatalf("confirmations %+v", results)
		}
	}
	if n := strings.Count(f.git(f.path("", "web"), "worktree", "list", "--porcelain"), "worktree "); n != 2 {
		t.Fatalf("checkouts %d", n)
	}
}

func TestFailedExtraRepositoryCannotPoisonOtherCheckouts(t *testing.T) {
	f := newFixture(t, "web")
	f.repositories["extra"].CredentialID = "revoked"
	child := f.create(api.SpaceInput{Name: "sample", Branch: "work", Repos: []api.Pick{{RepositoryID: "extra"}, {RepositoryID: "api"}}})
	if child.Ready || child.Repos[0].Error != "unavailable" || !child.Repos[1].Ready {
		t.Fatalf("partial checkout %+v", child)
	}
	loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, "")
	if err != nil || !loc.Ready || len(loc.Repos) != 1 || loc.Repos[0].RepositoryID != "web" {
		t.Fatalf("project boot %+v %v", loc, err)
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatalf("restore: %v", err)
	}
	f.repositories["api"].CredentialID = "revoked"
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb.WorktreePreflight()); err == nil {
		t.Fatal("preflight accepted a missing credential required on restore")
	}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("missing recovery credential for active repository")
	}
}

func TestMissingCheckoutCannotBeClonedAgain(t *testing.T) {
	f := newFixture(t, "web")
	empty := f.create(api.SpaceInput{Name: "Empty", Repos: []api.Pick{}})
	base := f.path("", "web")
	if err := os.Rename(base, base+"-old"); err != nil {
		t.Fatal(err)
	}
	child := f.create(api.SpaceInput{Name: "test", SourceSpaceID: empty.ID, Branch: "work", Repos: []api.Pick{{RepositoryID: "web"}}})
	if child.Ready || child.Repos[0].Error != "unsafeDirectory" {
		t.Fatalf("missing checkout %+v", child)
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("missing repository was replaced")
	}
}

func TestRestoredCopyDoesNotModifyOriginalAndChecksParentIdentity(t *testing.T) {
	f := newFixture(t, "web")
	work := f.create(api.SpaceInput{Name: "work", Branch: "work"})
	original := f.path(work.ID, "web")
	originalMeta := f.git(original, "rev-parse", "--absolute-git-dir")
	before := read(t, filepath.Join(originalMeta, "gitdir"))
	restored := filepath.Join(t.TempDir(), "workspace")
	if err := os.CopyFS(filepath.Join(filepath.Dir(restored), "source"), os.DirFS(f.source())); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(restored, os.DirFS(f.workspace)); err != nil {
		t.Fatal(err)
	}
	f.workspace = restored
	f.sb = &gateway.Sandbox{Executor: f.commands.Run, WorkspaceDir: restored}
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(originalMeta, "gitdir")) != before || f.git(original, "rev-parse", "--show-toplevel") != original {
		t.Fatal("modified original repository")
	}
	local := f.path(work.ID, "web")
	if f.git(local, "rev-parse", "--show-toplevel") != local {
		t.Fatal("restored worktree still points to original")
	}
	f.git(local, "switch", "-c", "unrelated")
	nested := f.create(api.SpaceInput{Name: "nested", Branch: "nested", SourceSpaceID: work.ID})
	if nested.Ready || nested.Repos[0].Error != "unsafeDirectory" {
		t.Fatalf("accepted unexpected parent branch: %+v", nested)
	}
	f.git(local, "switch", "work")
	write(t, filepath.Join(f.git(local, "rev-parse", "--absolute-git-dir"), "grasp.json"), "null")
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err == nil {
		t.Fatal("missing ownership receipt accepted")
	}
}

func TestLateCheckoutCannotRecreateRemovedMember(t *testing.T) {
	for _, action := range []string{"delete", "exclude"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t, "web", "api")
			f.service.SetWorkspaceSessions(new(sessionRemoval))
			var id string
			wait := func(ctx context.Context, user, project string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
				list, err := f.service.List(ctx, user)
				if err != nil {
					t.Fatal(err)
				}
				id = list[0].Spaces[1].ID
				if action == "delete" {
					_, err = f.service.DeleteSpace(ctx, user, project, id, api.DeleteInput{})
				} else {
					_, err = f.service.Retry(ctx, user, project, id, api.RetryInput{Exclude: []string{"web"}})
				}
				if err != nil {
					t.Fatal(err)
				}
				return f.acquire(ctx, user, project, repos)
			}
			other := projects.New(f.db, f.repositories, wait, nil)
			_, err := other.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{RequestID: uuid.NewString(), Name: "topic", Branch: "topic"})
			status(t, err, 409)
			if _, err = os.Stat(filepath.Join(f.workspace, ".grasp-spaces", id, "web")); !os.IsNotExist(err) || f.git(f.path("", "web"), "branch", "--list", "topic") != "" {
				t.Fatal("stale checkout published")
			}
		})
	}
}
