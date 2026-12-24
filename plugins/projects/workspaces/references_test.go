package projects_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/lifecycle"
	catalogmodule "github.com/cocofhu/grasp/plugins/projects/repositories"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	repositoryschema "github.com/cocofhu/grasp/plugins/projects/repositories/schema"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

type catalogCheckout struct {
	catalog *catalogmodule.Service
	service *projects.Service
	web     *repositoryapi.Repository
	dir     string
}

func projectCatalog(t *testing.T, f *fixture) *catalogmodule.Service {
	t.Helper()
	if err := f.db.AutoMigrate(repositoryschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	return catalogmodule.New(f.db, nil, lifecycle.NewRepositoryLifecycle(f.db, catalogmodule.NewRows(f.db), projects.NewRepositoryReferences(f.db)))
}

func prepareChildCheckout(t *testing.T, f *fixture) catalogCheckout {
	t.Helper()
	catalog := projectCatalog(t, f)
	web, err := catalog.Create(repositoryapi.Input{Name: "web", RepoURL: f.repositories["web"].RepoURL, DefaultBranch: "main"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	service := projects.New(f.db, catalog, f.acquire, nil)
	t.Cleanup(service.Stop)
	child, err := service.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{
		RequestID: uuid.NewString(), Name: "Checkout", Branch: "feature", Repos: []api.Pick{{RepositoryID: web.ID}},
	})
	if err != nil || !child.Ready {
		t.Fatalf("checkout %+v: %v", child, err)
	}
	return catalogCheckout{catalog: catalog, service: service, web: web, dir: f.path(child.ID, "web")}
}

func TestColdRestoreUsesOriginalChildRepositoryAfterCatalogMove(t *testing.T) {
	for _, when := range []string{"before preflight", "after backup"} {
		t.Run(when, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			checkout := prepareChildCheckout(t, f)
			web, dir := checkout.web, checkout.dir
			draft := filepath.Join(dir, "price.txt")
			write(t, draft, "local draft")
			move := func() {
				t.Helper()
				input := repositoryapi.Input{Name: "web", RepoURL: "https://example.invalid/moved/web.git", DefaultBranch: "main"}
				if _, err := checkout.catalog.Update(web.ID, input); err != nil {
					t.Fatal(err)
				}
			}
			if when == "before preflight" {
				move()
			}
			if err := checkout.service.Validate(ctx, "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
				t.Fatal(err)
			}
			coldRestoreProject(t, f)
			if when == "after backup" {
				move()
			}
			if err := checkout.service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
				t.Fatal("cannot restore original checkout", err)
			}
			if f.git(dir, "config", "remote.origin.url") != web.RepoURL || read(t, draft) != "local draft" {
				t.Fatal("original checkout or local draft changed")
			}
		})
	}
}

func TestMovedRepositoryDoesNotSupplyCredentialsToPreviousCheckout(t *testing.T) {
	f := newFixture(t)
	child := f.create(api.SpaceInput{Name: "work", Repos: []api.Pick{{RepositoryID: "web"}}})
	if !child.Ready {
		t.Fatal("missing checkout")
	}
	f.repositories["web"].RepoURL = "https://example.invalid/moved/web.git"
	f.repositories["web"].CredentialID = "belongs-to-new-address"
	if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
		t.Fatalf("restore tried to use the new location: %v", err)
	}
	if _, err := f.service.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{
		RequestID: uuid.NewString(), Name: "different", Repos: []api.Pick{{RepositoryID: "web"}},
	}); err == nil {
		t.Fatal("new checkout mixed two addresses for one repository")
	}
}

func TestChildOnlyRepositorySurvivesRepositoryDeletionAttempt(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	checkout := prepareChildCheckout(t, f)
	catalog, service, web := checkout.catalog, checkout.service, checkout.web
	check := func(user, paths string) {
		t.Helper()
		err := catalog.Delete(ctx, web.ID, user)
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Status != http.StatusConflict || failure.Code != projectscodes.RepositoryInUse || failure.Params["locations"] != paths {
			t.Fatalf("removal as %s: %+v", user, failure)
		}
	}
	check("alice", "Shop / Checkout")
	check("bob", "")
	if err := service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateProject(ctx, "bob", api.ProjectInput{Name: "Private", RequestID: uuid.NewString(),
		Repos: []reporef.RepoChoice{{RepositoryID: web.ID}}}); err != nil {
		t.Fatal(err)
	}
	check("bob", "Private")
	check("alice", "Shop / Checkout")
	unused, err := catalog.Create(repositoryapi.Input{Name: "api", RepoURL: f.repositories["api"].RepoURL}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Delete(ctx, unused.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	// Model a deletion after selection was validated but before publication.
	err = catalog.PublishReferences(ctx, []string{unused.ID}, func(context.Context) error {
		t.Fatal("published a stale repository")
		return nil
	})
	status(t, err, http.StatusNotFound)
}

func TestRootCheckoutUsesOnlySubmittedBranch(t *testing.T) {
	for _, tc := range []struct{ branch, want, price string }{
		{"", "main", "100\n"},
		{"release", "release", "321\n"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			f := newProjectFixture(t, projectDB(t))
			remote := f.git(f.workspace, "ls-remote", "--get-url", f.repositories["api"].RepoURL)
			f.git(remote, "switch", "release")
			write(t, filepath.Join(remote, "price.txt"), "321\n")
			f.git(remote, "commit", "-am", "release price")
			f.git(remote, "switch", "main")
			catalog := projectCatalog(t, f)
			repo, err := catalog.Create(repositoryapi.Input{Name: "api", RepoURL: f.repositories["api"].RepoURL, DefaultBranch: "release"}, "alice")
			if err != nil {
				t.Fatal(err)
			}
			service := projects.New(f.db, catalog, f.acquire, nil)
			t.Cleanup(service.Stop)
			in := rootInput(reporef.RepoChoice{RepositoryID: repo.ID, Branch: tc.branch})
			request(t, httpHandler(service), "alice", "POST", "/projects", in, 200, &f.root)
			root := f.root.Spaces[0]
			if !root.Ready || root.Repos[0].Branch != tc.want || f.git(f.path("", "api"), "branch", "--show-current") != tc.want ||
				read(t, f.path("", "api", "price.txt")) != tc.price {
				t.Fatalf("checkout for branch %q: %+v", tc.branch, root)
			}
		})
	}
}
