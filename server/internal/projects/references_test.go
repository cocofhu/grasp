package projects_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/projects"
	"github.com/cocofhu/grasp/internal/projects/api"
	catalogmodule "github.com/cocofhu/grasp/internal/repositories"
	repositoryapi "github.com/cocofhu/grasp/internal/repositories/api"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	repositoryschema "github.com/cocofhu/grasp/internal/repositories/schema"
)

func TestColdRestoreUsesOriginalChildRepositoryAfterCatalogMove(t *testing.T) {
	for _, when := range []string{"before preflight", "after backup"} {
		t.Run(when, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			if err := f.db.AutoMigrate(repositoryschema.Tables()...); err != nil {
				t.Fatal(err)
			}
			catalog := catalogmodule.New(f.db, nil, lifecycle.NewRepositoryLifecycle(f.db, catalogmodule.NewRows(f.db), projects.NewRepositoryReferences(f.db)))
			input := repositoryapi.Input{Name: "web", RepoURL: f.repositories["web"].RepoURL, DefaultBranch: "main"}
			web, err := catalog.Create(input, "alice")
			if err != nil {
				t.Fatal(err)
			}
			service := projects.New(f.db, catalog, f.acquire, nil)
			t.Cleanup(service.Stop)
			child, err := service.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{
				RequestID: uuid.NewString(), Name: "Checkout", Branch: "feature", Repos: []api.Pick{{RepositoryID: web.ID}},
			})
			if err != nil || !child.Ready {
				t.Fatalf("checkout %+v: %v", child, err)
			}
			dir := f.path(child.ID, "web")
			draft := filepath.Join(dir, "price.txt")
			write(t, draft, "local draft")
			move := func() {
				t.Helper()
				input.RepoURL = "https://example.invalid/moved/web.git"
				if _, err := catalog.Update(web.ID, input); err != nil {
					t.Fatal(err)
				}
			}
			if when == "before preflight" {
				move()
			}
			if err := service.Validate(ctx, "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
				t.Fatal(err)
			}
			coldRestoreProject(t, f)
			if when == "after backup" {
				move()
			}
			if err := service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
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
	if err := f.db.AutoMigrate(repositoryschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	catalog := catalogmodule.New(f.db, nil, lifecycle.NewRepositoryLifecycle(f.db, catalogmodule.NewRows(f.db), projects.NewRepositoryReferences(f.db)))
	web, err := catalog.Create(repositoryapi.Input{Name: "web", RepoURL: f.repositories["web"].RepoURL, DefaultBranch: "main"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	service := projects.New(f.db, catalog, f.acquire, nil)
	child, err := service.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{
		RequestID: uuid.NewString(), Name: "Checkout", Branch: "feature", Repos: []api.Pick{{RepositoryID: web.ID}},
	})
	if err != nil || !child.Ready {
		t.Fatalf("checkout %+v: %v", child, err)
	}
	check := func(user, paths string) {
		t.Helper()
		err := catalog.Delete(ctx, web.ID, user)
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Status != http.StatusConflict || failure.Code != apperr.RepositoryInUse || failure.Params["locations"] != paths {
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
