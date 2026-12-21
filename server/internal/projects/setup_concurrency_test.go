package projects_test

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/projects"
	"github.com/cocofhu/grasp/internal/projects/api"
	"github.com/cocofhu/grasp/internal/projects/internal/store"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	"github.com/cocofhu/grasp/internal/worktree"
)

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
