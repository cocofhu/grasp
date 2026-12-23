package projects_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func (f *fixture) configure(script string) {
	f.t.Helper()
	var updated api.Project
	request(f.t, f.router, "alice", "PATCH", "/projects/"+f.root.ID+"/setup", api.SetupConfig{RepositoryID: "web", Script: &script}, 200, &updated)
	if updated.SetupScripts["web"] != script {
		f.t.Fatal("setup script was not persisted")
	}
}

func (f *fixture) awaitSetup(id string) api.Setup {
	f.t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	for {
		rows, err := f.service.List(f.t.Context(), "alice")
		if err != nil {
			f.t.Fatal(err)
		}
		for _, project := range rows {
			for _, sp := range project.Spaces {
				if sp.ID != id {
					continue
				}
				job := sp.Repos[0].Setup
				if !sp.Ready || job == nil {
					f.t.Fatal("setup blocked checkout or lost its state")
				}
				if job.State == api.SetupFailed || job.State == api.SetupSucceeded {
					return *job
				}
			}
		}
		select {
		case <-deadline.C:
			f.t.Fatal("setup never finished")
		case <-poll.C:
		}
	}
}

func TestWorktreeSetupIsIndependentAndRetryable(t *testing.T) {
	f := newFixture(t, "web")
	base := filepath.Join(f.workspace, "web")
	write(t, filepath.Join(base, ".env"), "base")
	write(t, filepath.Join(base, ".worktreeinclude"), "# local overrides\n.env\nprice.txt\nmissing\n")
	write(t, filepath.Join(base, "price.txt"), "uncommitted")
	f.configure("test \"$(cat .env)\" = base && echo got-base; echo error >&2; exit 9")
	sp := f.create(api.SpaceInput{Name: "Setup"})
	if !sp.Ready || sp.Repos[0].Setup == nil || sp.Repos[0].Setup.State != api.SetupQueued {
		t.Fatalf("expected immediate checkout with queued job: %+v", sp)
	}
	if job := f.awaitSetup(sp.ID); job.State != api.SetupFailed || job.Copied != 1 || !strings.Contains(job.Log, "got-base") || !strings.Contains(job.Log, "error") || !strings.Contains(job.Log, "Exit code 9") {
		t.Fatalf("unexpected job result: %+v", job)
	}
	if read(t, f.path(sp.ID, "web", "price.txt")) != "100\n" {
		t.Fatal("copied tracked edits")
	}
	write(t, f.path(sp.ID, "web", ".env"), "edited")
	f.configure("test \"$PWD\" = \"$GRASP_WORKTREE_ROOT\"; test \"$PWD\" != \"$GRASP_REPO_ROOT\"; cat .env >> stamp; printf '%05000d' 0; echo done")
	url := f.spaces() + "/" + sp.ID + "/setup"
	for range 2 {
		request(t, f.router, "alice", "POST", url, api.SetupInput{RepositoryID: "web"}, 200, nil)
	}
	if job := f.awaitSetup(sp.ID); job.State != api.SetupSucceeded || !strings.HasSuffix(job.Log, "done\n") || len(job.Log) > 4096 {
		t.Fatalf("unexpected retry state %s, log length %d", job.State, len(job.Log))
	}
	request(t, f.router, "alice", "POST", url, api.SetupInput{RepositoryID: "web"}, 200, nil)
	if read(t, f.path(sp.ID, "web", "stamp")) != "edited" {
		t.Fatal("duplicate command or overwritten .env")
	}
	f.configure("")
	write(t, filepath.Join(base, ".worktreeinclude"), "")
	fresh := f.create(api.SpaceInput{Name: "No command"})
	if fresh.Repos[0].Setup != nil {
		t.Fatal("default checkout executed setup")
	}
}

func TestSetupScopeAndIncludePaths(t *testing.T) {
	f := newFixture(t, "web")
	url := "/projects/" + f.root.ID + "/setup"
	request(t, f.router, "bob", "PATCH", url, api.SetupConfig{RepositoryID: "web", Script: new("echo hello")}, 404, nil)
	for _, in := range []api.SetupConfig{{RepositoryID: "web"}, {RepositoryID: "other", Script: new("pwd")}, {RepositoryID: "web", Script: new(strings.Repeat("x", 8193))}, {RepositoryID: "web", Script: new("bad\x00input")}} {
		request(t, f.router, "alice", "PATCH", url, in, 400, nil)
	}
	request(t, f.router, "alice", "POST", f.spaces()+"/"+f.root.DefaultSpaceID+"/setup", api.SetupInput{RepositoryID: "web"}, 400, nil)
	base := filepath.Join(f.workspace, "web")
	if err := os.Symlink(filepath.Join(base, "price.txt"), filepath.Join(base, ".env")); err != nil {
		t.Fatal(err)
	}
	for _, unsafe := range []string{"../web/.env", ".env", "/etc", ".git/config", "*.env"} {
		write(t, filepath.Join(base, ".worktreeinclude"), unsafe)
		sp := f.create(api.SpaceInput{Name: "Unsafe path"})
		if !sp.Ready || sp.Repos[0].Setup == nil || sp.Repos[0].Setup.State != api.SetupFailed {
			t.Fatalf("unsafe path %q should fail only initialization", unsafe)
		}
		if _, err := os.Lstat(f.path(sp.ID, "web", ".env")); !os.IsNotExist(err) {
			t.Fatal("unexpected included file")
		}
	}
}

func TestStopCancelsSetupAndWaitsForSandboxRelease(t *testing.T) {
	f := newFixture(t, "web")
	f.configure("echo setup")
	started, cancelled := make(chan struct{}), make(chan struct{})
	unblock, released := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	acquire := func(ctx context.Context, user, project string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
		// The first lease prepares the checkout. Only intercept the setup
		// command on the second lease, after the checkout is ready.
		if calls.Add(1) != 2 {
			return f.acquire(ctx, user, project, repos)
		}
		restore := gateway.SetExecHook(func(ctx context.Context, _ string, _ int, _ string, _ io.Reader) ([]byte, error) {
			close(started)
			select {
			case <-ctx.Done():
				close(cancelled)
				<-unblock
			case <-unblock:
			}
			return nil, ctx.Err()
		})
		return f.sb, func() {
			restore()
			close(released)
		}, nil
	}
	svc := projects.New(f.db, f.repositories, acquire, nil)
	t.Cleanup(svc.Stop)
	t.Cleanup(func() { close(unblock) })
	f.router = httpHandler(svc)
	child := f.create(api.SpaceInput{Name: "Interrupted"})
	wait := func(ch <-chan struct{}, event string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", event)
		}
	}
	wait(started, "setup command")
	done := make(chan struct{})
	go func() {
		svc.Stop()
		close(done)
	}()
	wait(cancelled, "setup cancellation")
	select {
	case <-done:
		t.Fatal("Stop returned while the worker still held its lease")
	default:
	}
	unblock <- struct{}{}
	wait(done, "shutdown")
	select {
	case <-released:
	default:
		t.Fatal("Stop returned before sandbox release")
	}
	// A disconnected guest may still be executing the command. A retry
	// during the lease must not run it a second time.
	sp, err := f.service.RetrySetup(t.Context(), "alice", f.root.ID, child.ID, api.SetupInput{RepositoryID: "web"})
	if err != nil || sp.Repos[0].Setup.State != api.SetupRunning || calls.Load() != 2 {
		t.Fatalf("interrupted attempt was not fenced: %+v %v", sp, err)
	}
}

type delayedCheckout struct {
	worktree.Client
	duration time.Duration
	calls    atomic.Int32
}

func (c *delayedCheckout) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	if in.RepoDir != "web" {
		time.Sleep(c.duration)
	}
	return worktree.CheckoutResult{BaseSHA: strings.Repeat("a", 40), Branch: in.Branch}, ctx.Err()
}

func (c *delayedCheckout) PopulateWorktree(context.Context, worktree.Tree) (worktree.SetupResult, error) {
	return worktree.SetupResult{}, nil
}

func (c *delayedCheckout) RunWorktreeSetup(context.Context, worktree.Tree, string) (worktree.SetupResult, error) {
	c.calls.Add(1)
	return worktree.SetupResult{}, nil
}

func TestSetupDeadlineStartsAfterOtherCheckouts(t *testing.T) {
	// Cover both the six-minute execution timeout and seven-minute lease.
	for _, delay := range []time.Duration{195 * time.Second, 4 * time.Minute} {
		t.Run(delay.String(), func(t *testing.T) {
			f := newFixture(t, "web", "api", "extra")
			f.configure("echo init")
			synctest.Test(t, func(t *testing.T) {
				sb := &delayedCheckout{Client: f.sb, duration: delay}
				acquire := func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
					return sb, func() {}, nil
				}
				svc := projects.New(f.db, f.repositories, acquire, nil)
				defer svc.Stop()
				sp, err := svc.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{
					Name: "Demo", RequestID: uuid.NewString(),
					Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "api"}, {RepositoryID: "extra"}},
				})
				if err != nil || !sp.Ready || sp.Repos[0].Setup == nil || sp.Repos[0].Setup.State != api.SetupQueued {
					t.Fatalf("initial setup state: %+v, %v", sp, err)
				}
				synctest.Wait()
				got, err := svc.RetrySetup(t.Context(), "alice", f.root.ID, sp.ID, api.SetupInput{RepositoryID: "web"})
				if err != nil || sb.calls.Load() != 1 || got.Repos[0].Setup.State != api.SetupSucceeded {
					t.Fatalf("setup calls=%d workspace=%+v err=%v", sb.calls.Load(), got, err)
				}
			})
		})
	}
}

func TestWorktreeIncludeLimitAcrossSetupRetries(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	base := f.path("", "web")
	write(t, filepath.Join(base, ".gitignore"), "local/\n")
	f.git(base, "commit", "-am", "ignore local")
	write(t, filepath.Join(base, ".worktreeinclude"), "local/\n")
	if err := os.Mkdir(filepath.Join(base, "local"), 0700); err != nil {
		t.Fatal(err)
	}
	resize := func(mib int64) {
		t.Helper()
		for _, name := range []string{"a", "b"} {
			path := filepath.Join(base, "local", name)
			write(t, path, name)
			if err := os.Truncate(path, mib<<20); err != nil {
				t.Fatal(err)
			}
		}
	}
	resize(17)
	sp := f.create(api.SpaceInput{Name: "Limits"})
	route := f.spaces() + "/" + sp.ID
	local := f.path(sp.ID, "web", "local")
	retry := func() {
		t.Helper()
		request(t, f.router, "alice", "POST", route+"/setup", api.SetupInput{RepositoryID: "web"}, 200, nil)
	}
	for attempt := range 2 {
		if attempt > 0 {
			retry()
		}
		if got := f.awaitSetup(sp.ID); got.State != api.SetupFailed {
			t.Fatalf("oversize setup: %+v", got)
		}
		if _, err := os.Lstat(local); !os.IsNotExist(err) {
			t.Fatalf("partial setup left a directory, stat=%v", err)
		}
	}
	// A previous attempt or the user may already have created the first file.
	if err := os.Mkdir(local, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(local, "a"), "user edit")
	retry()
	if got := f.awaitSetup(sp.ID); got.State != api.SetupFailed {
		t.Fatalf("existing file bypassed budget: %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(local, "b")); !os.IsNotExist(err) {
		t.Fatalf("unexpected second file, stat=%v", err)
	}
	resize(16)
	retry()
	if got := f.awaitSetup(sp.ID); got.State != api.SetupSucceeded || got.Copied != 1 {
		t.Fatalf("at limit: %+v", got)
	}
	if read(t, filepath.Join(local, "a")) != "user edit" {
		t.Fatal("overwrote existing file")
	}
	request(t, f.router, "alice", "POST", route+"/delete", "{}", 409, nil)
	if err := os.Remove(filepath.Join(local, "a")); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route+"/delete", "{}", 200, nil)
}

func TestIncludedPathByteBudgetSharedWithRemoval(t *testing.T) {
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	base := f.path("", "web")
	write(t, filepath.Join(base, ".gitignore"), "local/\n")
	f.git(base, "commit", "-am", "ignore local")
	write(t, filepath.Join(base, ".worktreeinclude"), "local/\n")
	// Each NUL-delimited path occupies 512 bytes, including 486 bytes of
	// multibyte components. Extending one name by a byte must block all copies.
	dir := filepath.Join("local", strings.Repeat("数", 81), strings.Repeat("据", 81))
	if err := os.MkdirAll(filepath.Join(base, dir), 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 1024 {
		name := fmt.Sprintf("%013d.txt", i)
		if len(filepath.Join(dir, name))+1 != 512 {
			t.Fatal("invalid path budget fixture")
		}
		write(t, filepath.Join(base, dir, name), "x")
	}
	short := filepath.Join(base, dir, "0000000000000.txt")
	if err := os.Rename(short, short+"x"); err != nil {
		t.Fatal(err)
	}
	child := f.create(api.SpaceInput{Name: "Path limits"})
	route := f.spaces() + "/" + child.ID
	if got := f.awaitSetup(child.ID); got.State != api.SetupFailed {
		t.Fatalf("oversize setup: %+v", got)
	}
	if _, err := os.Stat(f.path(child.ID, "web", "local")); !os.IsNotExist(err) {
		t.Fatalf("partial files copied before rejection: %v", err)
	}
	if err := os.Rename(short+"x", short); err != nil {
		t.Fatal(err)
	}
	request(t, f.router, "alice", "POST", route+"/setup", api.SetupInput{RepositoryID: "web"}, 200, nil)
	if got := f.awaitSetup(child.ID); got.State != api.SetupSucceeded || got.Copied != 1024 {
		t.Fatalf("at limit: %+v", got)
	}
	request(t, f.router, "alice", "POST", route+"/delete", "{}", 200, nil)
}
