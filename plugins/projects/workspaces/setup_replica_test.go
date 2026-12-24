package projects_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func TestLateSetupAfterPeerRetry(t *testing.T) {
	f := newFixture(t, "web")
	f.configure("echo init")
	// Two services see one database and the same test checkout. No shell commands run.
	guest := &delayedCheckout{Client: f.sb}
	acquire := func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return guest, func() {}, nil
	}

	wall := time.Now()

	synctest.Test(t, func(t *testing.T) {
		time.Sleep(wall.Add(-7*time.Minute - 15*time.Second).Sub(time.Now()))
		peer := projects.New(f.db, f.repositories, acquire, nil)
		defer peer.Stop()
		var opens atomic.Int32
		unblock := make(chan struct{})
		resume := sync.OnceFunc(func() { close(unblock) })
		a := projects.New(f.db, f.repositories, func(ctx context.Context, user, project string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
			if opens.Add(1) == 2 {
				select {
				case <-unblock:
				case <-ctx.Done():
					return nil, nil, ctx.Err()
				}
			}
			return acquire(ctx, user, project, repos)
		}, nil)
		defer a.Stop()
		defer resume()
		sp, err := a.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{Name: "Test", RequestID: uuid.NewString(), Repos: []api.Pick{{RepositoryID: "web"}}})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if opens.Load() != 2 || guest.calls.Load() != 0 {
			t.Fatal("expected the first setup worker to wait for the sandbox")
		}
		time.Sleep(5*time.Minute + 15*time.Second)
		row, err := store.New(f.db).Space(t.Context(), f.root.ID, sp.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job := row.Repos[0].Setup; job.State != api.SetupRunning || job.StartedAt.Before(wall.Add(-time.Minute)) {
			t.Fatalf("setup used the controller clock: %+v", job)
		}
		// Simulate an explicit retry completing after the old attempt expired.
		row.Repos[0].Setup.StartedAt = wall.Add(-time.Hour)
		if err := store.New(f.db).SaveProgress(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if _, err := peer.RetrySetup(t.Context(), "alice", f.root.ID, sp.ID, api.SetupInput{RepositoryID: "web"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		before := guest.calls.Load()
		if before != 1 {
			t.Fatalf("retry ran %d times", before)
		}
		resume()
		synctest.Wait()
		if count := guest.calls.Load(); count != 1 {
			t.Errorf("peer finished %d setup, late original worker raised total to %d", before, count)
		}
	})
}
