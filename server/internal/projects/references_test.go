package projects_test

import (
	"context"
	"errors"
	"net/http"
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
