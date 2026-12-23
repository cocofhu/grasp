package lifecycle_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/lifecycle"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestRepositoryRemovalRespectsPendingCheckouts(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: fixture.driver, Path: filepath.Join(t.TempDir(), "repository.db")}
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			catalog := repositories.New(db, nil, lifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db)))
			s := projects.New(db, catalog, nil, nil)
			p, err := catalog.Create(repositoryapi.Input{Name: "API", RepoURL: "https://example.invalid/api.git"}, "owner")
			if err != nil {
				t.Fatal(err)
			}
			root, err := s.CreateProject(t.Context(), "owner", projectapi.ProjectInput{Name: "Shop", RequestID: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			child, err := s.CreateSpace(t.Context(), "owner", root.ID, projectapi.SpaceInput{
				Name: "API", RequestID: uuid.NewString(), Repos: []projectapi.Pick{{RepositoryID: p.ID, Branch: "fix"}},
			})
			if err != nil || child.Ready || len(child.Repos) != 1 {
				t.Fatalf("pending checkout %+v: %v", child, err)
			}
			if err := catalog.Delete(t.Context(), strings.ToUpper(p.ID), "owner"); err == nil {
				t.Fatal("noncanonical ID bypassed the reference check")
			}
			err = catalog.Delete(t.Context(), p.ID, "owner")
			var failure *apperr.Error
			if !errors.As(err, &failure) || failure.Code != projectscodes.RepositoryInUse || failure.Params["locations"] != "Shop / API" {
				t.Fatalf("unexpected conflict: %+v", failure)
			}
			if _, err := catalog.Get(p.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}
