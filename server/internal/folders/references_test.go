package folders_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/folders"
	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/project"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/project/schema"
	"github.com/cocofhu/grasp/internal/repository"
)

func TestChildOnlyRepositorySurvivesProjectDeletionAttempt(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if err := f.db.AutoMigrate(schema.Tables()...); err != nil {
		t.Fatal(err)
	}
	catalog := project.New(f.db, nil, lifecycle.NewProjectLifecycle(f.db, project.NewRows(f.db), folders.NewProjectReferences(f.db)))
	web, err := catalog.Create(projectapi.Input{Name: "web", RepoURL: f.projects["web"].RepoURL, DefaultBranch: "main"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	service := folders.New(f.db, catalog, f.acquire, nil)
	child, err := service.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{
		RequestID: uuid.NewString(), Name: "Checkout", Branch: "feature", Repos: []api.Pick{{ProjectID: web.ID}},
	})
	if err != nil || !child.Ready {
		t.Fatalf("checkout %+v: %v", child, err)
	}
	check := func(user, paths string) {
		t.Helper()
		err := catalog.Delete(ctx, web.ID, user)
		var failure *apperr.Error
		if !errors.As(err, &failure) || failure.Status != http.StatusConflict || failure.Code != apperr.ProjectInUse || failure.Params["locations"] != paths {
			t.Fatalf("removal as %s: %+v", user, failure)
		}
	}
	check("alice", "Shop / Checkout")
	check("bob", "")
	if err := service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateFolder(ctx, "bob", api.FolderInput{Name: "Private", RequestID: uuid.NewString(),
		Repos: []repository.RepoChoice{{ProjectID: web.ID}}}); err != nil {
		t.Fatal(err)
	}
	check("bob", "Private")
	check("alice", "Shop / Checkout")
	unused, err := catalog.Create(projectapi.Input{Name: "api", RepoURL: f.projects["api"].RepoURL}, "alice")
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
