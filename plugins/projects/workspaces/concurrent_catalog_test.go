package projects_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

type delayedClone struct {
	*checkoutCatalog
	checked chan struct{}
	proceed chan struct{}
}

func (g *delayedClone) PrepareWorktree(ctx context.Context, in worktree.CheckoutInput) (worktree.CheckoutResult, error) {
	result, err := g.Sandbox.PrepareWorktree(ctx, in)
	if in.RepoDir == "api" {
		close(g.checked)
		select {
		case <-g.proceed:
		case <-ctx.Done():
			return worktree.CheckoutResult{}, ctx.Err()
		}
	}
	return result, err
}

func TestConcurrentCloneCatalog(t *testing.T) {
	forWorkspaceDatabases(t, checkConcurrentCloneCatalog)
}

func checkConcurrentCloneCatalog(t *testing.T, db *gorm.DB) {
	for _, tc := range []struct {
		name, base string
		want       []string
	}{
		{"commit", "main", []string{"repo:api", "repo:extra"}},
		{"rollback", "missing", []string{"repo:extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixtureWithDB(t, db, "web")
			f.repositories["api"].CredentialID = "api"
			f.repositories["extra"].CredentialID = "extra"
			guest := &delayedClone{checkoutCatalog: &checkoutCatalog{Sandbox: f.sb}, checked: make(chan struct{}), proceed: make(chan struct{})}
			controller := func() *projects.Service {
				service := projects.New(f.db, f.repositories, rootCheckoutHook{Client: guest}.acquire, func(id string) (envauth.GitCredentialValue, bool) {
					return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Host: "https://example.invalid", Secret: "fixture-" + id}, true
				})
				t.Cleanup(service.Stop)
				return service
			}
			first, second := controller(), controller()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			create := func(s *projects.Service, repo, base string) (api.Space, error) {
				return s.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{Name: repo, RequestID: uuid.NewString(), Repos: []api.Pick{{RepositoryID: repo, BaseRef: base}}})
			}
			var a api.Space
			var firstErr error
			done := make(chan struct{})
			resume := sync.OnceFunc(func() { close(guest.proceed); <-done })
			go func() { defer close(done); a, firstErr = create(first, "api", tc.base) }()
			defer resume()
			select {
			case <-guest.checked:
			case <-done:
				t.Fatalf("first checkout did not run: %+v %v", a, firstErr)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			b, err := create(second, "extra", "main")
			if err != nil || !b.Ready {
				t.Fatalf("other workspace blocked by Git I/O: %+v %v", b, err)
			}
			if !slices.Equal(guest.installed, []string{"repo:api", "repo:extra"}) {
				t.Errorf("lost an active binding: %v", guest.installed)
			}
			resume()
			if firstErr != nil || a.Ready != (tc.base == "main") || !slices.Equal(guest.installed, tc.want) {
				t.Fatalf("final catalog %v for first checkout %+v, %v", guest.installed, a, firstErr)
			}
		})
	}
}

func TestCatalogPublicationReleasesProjectOnFailure(t *testing.T) {
	f := newFixture(t, "web")
	ctx := t.Context()
	owner, peer := store.New(f.db), store.New(f.db)
	project, err := owner.Project(ctx, "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("catalog installer disconnected")
	err = owner.WithGitCatalog(ctx, project, func(ctx context.Context, current store.Project, _ []store.TaskSpace) error {
		if current.GitCatalogUntil == 0 {
			t.Fatal("publisher has no reservation")
		}
		// The other controller's local time is past the entire lease.
		fast := time.Now().Add(7 * time.Minute)
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(fast.Sub(time.Now()))
			wait, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			err := peer.WithGitCatalog(wait, project, func(context.Context, store.Project, []store.TaskSpace) error {
				t.Fatal("two publishers entered the same project")
				return nil
			})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("competing publisher: %v", err)
			}
		})
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("missing installer error: %v", err)
	}
	current, err := owner.Project(ctx, "alice", f.root.ID)
	if err != nil || current.GitCatalogUntil != 0 || current.Revision != project.Revision {
		t.Fatalf("stale publisher: %d, %v", current.GitCatalogUntil, err)
	}
}

func TestCatalogCancellationPreservesDatabaseError(t *testing.T) {
	f := newFixture(t, "web")
	s := store.New(f.db)
	project, err := s.Project(t.Context(), "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const hook = "test:cancel_catalog_update"
	if err := f.db.Callback().Update().Before("gorm:begin_transaction").Register(hook, func(db *gorm.DB) {
		cancel()
		_ = db.AddError(sql.ErrTxDone)
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.db.Callback().Update().Remove(hook) }()
	err = s.WithGitCatalog(ctx, project, func(context.Context, store.Project, []store.TaskSpace) error {
		t.Fatal("cancelled reservation allowed publication")
		return nil
	})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("missing cancellation or rollback cause: %v", err)
	}
}

func TestExpiredCatalogPublisherCannotReleaseSuccessor(t *testing.T) {
	f := newFixture(t, "web")
	ctx := t.Context()
	owner := store.New(f.db)
	project, err := owner.Project(ctx, "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	const successor int64 = 123456789
	err = owner.WithGitCatalog(ctx, project, func(context.Context, store.Project, []store.TaskSpace) error {
		return f.db.Model(&project).UpdateColumn("git_catalog_until", successor).Error
	})
	status(t, err, 409)
	latest, err := owner.Project(ctx, "alice", f.root.ID)
	if err != nil || latest.GitCatalogUntil != successor {
		t.Fatalf("successor was unlocked: %d %v", latest.GitCatalogUntil, err)
	}
}

// A controller may exit after publishing a binding but before returning a
// checkout receipt. A replacement guest can use only confirmed checkouts.
func TestColdRestoreIgnoresUnconfirmedBinding(t *testing.T) {
	f := newFixture(t, "web")
	f.repositories["extra"].CredentialID = "revoked"
	child := f.create(api.SpaceInput{Name: "partial", Repos: []api.Pick{{RepositoryID: "extra"}}})
	if child.Ready {
		t.Fatal("expected a failed candidate")
	}
	until := time.Now().Add(time.Minute).Unix()
	if err := f.db.Model(&store.TaskSpace{}).Where("id = ?", child.ID).
		Updates(map[string]any{"checkout_until": until, "checkout_repo_id": "extra"}).Error; err != nil {
		t.Fatal(err)
	}
	f.repositories["web"].CredentialID = "web"
	guest := &checkoutCatalog{Sandbox: f.sb}
	svc := projects.New(f.db, f.repositories, f.acquire, func(id string) (envauth.GitCredentialValue, bool) {
		return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Host: "https://example.invalid", Secret: "fixture"}, id == "web"
	})
	t.Cleanup(svc.Stop)
	if err := svc.Validate(t.Context(), "alice", f.root.ID, guest); err != nil || !slices.Equal(guest.installed, []string{"repo:web"}) {
		t.Fatalf("restored an unconfirmed candidate: %v, %v", guest.installed, err)
	}
}
