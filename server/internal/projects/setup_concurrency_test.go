package projects_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/projects"
	"github.com/cocofhu/grasp/internal/projects/api"
	"github.com/cocofhu/grasp/internal/projects/internal/store"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	"github.com/cocofhu/grasp/internal/worktree"
)

func TestSetupDisconnectKeepsLeaseAndGuestLock(t *testing.T) {
	f := newFixture(t, "web")
	f.configure(`echo "$$" >> attempts
mkdir init.lock || { touch overlap; exit 0; }
while [[ ! -f release && $SECONDS -lt 30 ]]; do sleep 0.05; done
rmdir init.lock`)

	// Drop only the setup SSH session. Kill its Python supervisor after
	// Bash starts, leaving the command in its own guest process group.
	type session struct {
		ctx context.Context
		cmd *exec.Cmd
	}
	started := make(chan session, 1)
	var calls atomic.Int32
	controller := projects.New(f.db, f.repositories, func(ctx context.Context, user, id string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
		if calls.Add(1) != 2 {
			return f.acquire(ctx, user, id, repos)
		}
		restore := gateway.SetExecHook(func(ctx context.Context, _ string, _ int, _ string, stdin io.Reader) ([]byte, error) {
			cmd := exec.CommandContext(ctx, "python3", "-s")
			cmd.Stdin = stdin
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			started <- session{ctx, cmd}
			_ = cmd.Wait()
			return nil, io.ErrUnexpectedEOF
		})
		return f.sb, restore, nil
	}, nil)
	t.Cleanup(controller.Stop)
	f.router = httpHandler(controller)
	child := f.create(api.SpaceInput{Name: "Disconnected"})
	dir := f.path(child.ID, "web")
	release := filepath.Join(dir, "release")
	defer func() { _ = os.WriteFile(release, nil, 0600) }()
	var sess session
	select {
	case sess = <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("setup did not start")
	}
	sandboxtest.WaitFor(t, "Bash to start", func() bool {
		_, err := os.Stat(filepath.Join(dir, "init.lock"))
		return err == nil
	})
	if err := sess.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sess.ctx.Done(): // Worker returned. The controller is still live.
	case <-time.After(10 * time.Second):
		t.Fatal("setup did not observe the disconnect")
	}

	ctx := t.Context()
	retry := func() *api.Setup {
		t.Helper()
		sp, err := f.service.RetrySetup(ctx, "alice", f.root.ID, child.ID, api.SetupInput{RepositoryID: "web"})
		if err != nil {
			t.Fatal(err)
		}
		return sp.Repos[0].Setup
	}
	if job := retry(); job == nil || job.State != api.SetupRunning {
		t.Fatalf("lost reply released the active lease: %+v", job)
	}
	db := store.New(f.db)
	row, err := db.Space(ctx, f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	row.Repos[0].Setup.StartedAt = time.Now().UTC().Add(-time.Hour)
	if err := db.SaveProgress(ctx, &row); err != nil {
		t.Fatal(err)
	}
	if job := retry(); job == nil || job.State != api.SetupFailed || !strings.Contains(job.Log, "still running") {
		t.Fatalf("an expired lease bypassed the guest lock: %+v", job)
	}
	// Exercise the command lock directly too. A disconnected command
	// could start after a retry has already finished copying files.
	r := child.Repos[0]
	tree := worktree.Tree{SpaceID: child.ID, RepoDir: r.RepoDirName, URL: f.repositories["web"].RepoURL, Branch: r.Branch, BaseSHA: r.BaseSHA}
	got, err := f.sb.RunWorktreeSetup(ctx, tree, "echo $$ >> attempts; touch overlap")
	if err != nil || !got.Failed || strings.Count(read(t, filepath.Join(dir, "attempts")), "\n") != 1 {
		t.Fatalf("second command entered a locked worktree: %+v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "overlap")); !os.IsNotExist(err) {
		t.Fatalf("overlapping setup scripts: %v", err)
	}
	write(t, release, "")
	sandboxtest.WaitFor(t, "Bash to release the worktree", func() bool {
		result, err := f.sb.PopulateWorktree(ctx, tree)
		return err == nil && !result.Failed
	})
	retry()
	if job := f.awaitSetup(child.ID); job.State != api.SetupSucceeded || strings.Count(read(t, filepath.Join(dir, "attempts")), "\n") != 2 {
		t.Fatalf("explicit retry after Bash exit: %+v", job)
	}
}

type editDuringCheckout struct {
	worktree.Client
	edit func(string)
}

func (c editDuringCheckout) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	if in.RepoDir == "api" {
		c.edit(in.SpaceID)
	}
	return c.Client.PrepareWorktree(ctx, in)
}

func TestSetupPinsScriptAcrossProjectEdits(t *testing.T) {
	const original = "echo original > which-script"
	for name, updated := range map[string]string{"replace": "echo replacement > which-script", "clear": ""} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "web", "api")
			f.configure(original)
			db := store.New(f.db)
			edited := false
			client := editDuringCheckout{f.sb, func(space string) {
				row, err := db.Space(t.Context(), f.root.ID, space)
				if err != nil || row.Repos[0].Setup == nil || row.Repos[0].Setup.State != api.SetupQueued || row.QueuedScripts["web"] != original {
					t.Fatalf("missing queued script before the second checkout: %v", err)
				}
				// A separate controller edits the settings while the first
				// one still owns the checkout reservation.
				view, err := f.service.ConfigureSetup(t.Context(), "alice", f.root.ID, api.SetupConfig{RepositoryID: "web", Script: &updated})
				if err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(view)
				if err != nil || strings.Contains(string(raw), "original") {
					t.Fatalf("private queued script leaked to project view: %v", err)
				}
				edited = true
			}}
			controller := projects.New(f.db, f.repositories, func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
				return client, func() {}, nil
			}, nil)
			t.Cleanup(controller.Stop)
			f.router = httpHandler(controller)
			child := f.create(api.SpaceInput{Name: "Queued", Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "api"}}})
			if !edited || !child.Ready {
				t.Fatalf("missing edit during checkout: %+v", child)
			}
			if job := f.awaitSetup(child.ID); job.State != api.SetupSucceeded || read(t, f.path(child.ID, "web", "which-script")) != "original\n" {
				t.Fatalf("the queued command changed: %+v", job)
			}
			row, err := db.Space(t.Context(), f.root.ID, child.ID)
			if err != nil || len(row.QueuedScripts) != 0 {
				t.Fatalf("claimed script remained in the workspace row: %v", err)
			}
		})
	}
}

func TestSetupMissingSnapshotRequiresExplicitRetry(t *testing.T) {
	f := newFixture(t, "web", "api")
	child := f.create(api.SpaceInput{Name: "Old queue", Repos: []api.Pick{
		{RepositoryID: "web"}, {RepositoryID: "api", BaseRef: "missing", Required: new(false)},
	}})
	f.configure("echo latest >> attempts")
	ctx := t.Context()
	db := store.New(f.db)
	row, err := db.Space(ctx, f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	row.Repos[0].Setup = &api.Setup{State: api.SetupQueued, StartedAt: time.Now().UTC()}
	if err := db.SaveProgress(ctx, &row); err != nil {
		t.Fatal(err)
	}
	// Completing an unrelated checkout dispatches the queued job.
	if _, err := f.service.Retry(ctx, "alice", f.root.ID, child.ID, api.RetryInput{Repos: []api.RetryPick{{RepositoryID: "api", BaseRef: new("")}}}); err != nil {
		t.Fatal(err)
	}
	if job := f.awaitSetup(child.ID); job.State != api.SetupFailed || !strings.Contains(job.Log, "unavailable") {
		t.Fatalf("unbound command: %+v", job)
	}
	if _, err := f.service.RetrySetup(ctx, "alice", f.root.ID, child.ID, api.SetupInput{RepositoryID: "web"}); err != nil {
		t.Fatal(err)
	}
	if job := f.awaitSetup(child.ID); job.State != api.SetupSucceeded || read(t, f.path(child.ID, "web", "attempts")) != "latest\n" {
		t.Fatalf("explicit retry failed to bind current settings: %+v", job)
	}
}

type heldSetup struct {
	worktree.Client
	done, finish chan struct{}
}

func (s *heldSetup) RunWorktreeSetup(ctx context.Context, tree worktree.Tree, script string) (worktree.SetupResult, error) {
	result, err := s.Client.RunWorktreeSetup(ctx, tree, script)
	close(s.done)
	select {
	case <-s.finish:
	case <-ctx.Done():
		return result, ctx.Err()
	}
	return result, err
}

type retryDuringSetup struct {
	*heldSetup
	await func(string) api.Setup
}

func (p retryDuringSetup) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	// Let the first worker publish while the second controller holds the
	// same space's reservation for a different repository.
	close(p.finish)
	p.await(in.SpaceID)
	return p.Client.PrepareWorktree(ctx, in)
}

func TestSetupCompletesDuringOptionalRetry(t *testing.T) {
	forWorkspaceDatabases(t, checkSetupDuringOptionalRetry)
}

func TestOptionalRetryLeavesExpiredSetupAlone(t *testing.T) {
	f := newFixture(t, "web", "api")
	child := f.create(api.SpaceInput{Name: "Mixed", Repos: []api.Pick{
		{RepositoryID: "web"}, {RepositoryID: "api", BaseRef: "missing", Required: new(false)},
	}})
	f.configure("echo retry")
	db := store.New(f.db)
	ctx := t.Context()
	row, err := db.Space(ctx, f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	expired := time.Now().UTC().Add(-time.Hour)
	row.Repos[0].Setup = &api.Setup{State: api.SetupQueued, StartedAt: expired}
	if err := db.SaveProgress(ctx, &row); err != nil {
		t.Fatal(err)
	}
	sp, err := f.service.Retry(ctx, "alice", f.root.ID, child.ID, api.RetryInput{Repos: []api.RetryPick{{RepositoryID: "api", BaseRef: new("")}}})
	if err != nil || !sp.Repos[1].Ready {
		t.Fatalf("optional retry: %+v, %v", sp, err)
	}
	if job := sp.Repos[0].Setup; job == nil || job.State != api.SetupFailed || !job.StartedAt.Equal(expired) {
		t.Fatalf("optional retry revived an interrupted command: %+v", job)
	}
}

func checkSetupDuringOptionalRetry(t *testing.T, db *gorm.DB) {
	f := newFixtureWithDB(t, db, "web", "api")
	f.configure("echo finished >> marker; echo success")
	ctl := &heldSetup{f.sb, make(chan struct{}), make(chan struct{})}
	makeService := func(client worktree.Client) *projects.Service {
		svc := projects.New(f.db, f.repositories, func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
			return client, func() {}, nil
		}, nil)
		t.Cleanup(svc.Stop)
		return svc
	}
	first, peer := makeService(ctl), makeService(retryDuringSetup{ctl, f.awaitSetup})
	f.router = httpHandler(first)
	child := f.create(api.SpaceInput{Name: "Mixed", Repos: []api.Pick{
		{RepositoryID: "web"}, {RepositoryID: "api", BaseRef: "missing", Required: new(false)},
	}})
	if !child.Ready || child.Repos[1].Error != "missingBase" {
		t.Fatalf("bad fixture %+v", child)
	}
	select {
	case <-ctl.done:
	case <-time.After(5 * time.Second):
		t.Fatal("setup did not start")
	}
	retried, err := peer.Retry(t.Context(), "alice", f.root.ID, child.ID, api.RetryInput{Repos: []api.RetryPick{{RepositoryID: "api", BaseRef: new("")}}})
	if err != nil || !retried.Repos[1].Ready {
		t.Fatalf("retry: %+v, %v", retried, err)
	}
	row, err := store.New(f.db).Space(t.Context(), f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	job := row.Repos[0].Setup
	if job.State != api.SetupSucceeded || !strings.Contains(job.Log, "success") ||
		read(t, f.path(child.ID, "web", "marker")) != "finished\n" || !row.Repos[1].Ready || row.CheckoutUntil != 0 {
		t.Fatalf("setup and checkout did not both persist: %+v, %+v", job, row)
	}
}

type slowCheckout struct{ worktree.Client }

func (p slowCheckout) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	if in.RepoDir != "web" {
		time.Sleep(4 * time.Minute)
	}
	return p.Client.PrepareWorktree(ctx, in)
}

func TestSetupAfterSlowCheckouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, "web", "api", "extra")
		f.configure("echo success | tee initialized")
		svc := projects.New(f.db, f.repositories, func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
			return slowCheckout{f.sb}, func() {}, nil
		}, nil)
		t.Cleanup(svc.Stop)
		f.router = httpHandler(svc)
		child := f.create(api.SpaceInput{Name: "Mixed", Repos: []api.Pick{{RepositoryID: "web"}, {RepositoryID: "api"}, {RepositoryID: "extra"}}})
		if !child.Ready || child.Repos[0].Setup == nil || child.Repos[0].Setup.State != api.SetupQueued {
			t.Fatalf("checkout failed: %+v", child)
		}
		job := f.awaitSetup(child.ID)
		if job.State != api.SetupSucceeded || !strings.Contains(job.Log, "success") || read(t, f.path(child.ID, "web", "initialized")) != "success\n" {
			t.Errorf("setup after two slow checkouts: %+v", job)
		}
	})
}
