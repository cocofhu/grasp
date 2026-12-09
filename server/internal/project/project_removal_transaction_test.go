package project_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/project"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
	"gorm.io/gorm"
)

func TestProjectRemovalRollsBackWorkflowDefaults(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			checkProjectRemovalRollback(t, fixture.driver, fixture.dsn)
		})
	}
}

func checkProjectRemovalRollback(t *testing.T, driver config.DatabaseDriver, dsn func(*testing.T) string) {
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "project.db")}
	if dsn != nil {
		cfg.DSN = dsn(t)
	}
	db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})

	removal := lifecycle.NewProjectRemoval(db, project.NewRowDeletion(db), workflow.NewProjectDefaultsCleaner(db))
	projects := project.New(db, nil, removal)
	selected, err := projects.Create(projectapi.Input{Name: "Selected", RepoURL: "https://example.com/selected.git"}, "")
	if err != nil {
		t.Fatal(err)
	}
	kept := repository.RepoChoice{ProjectID: "unrelated", Branch: "feature"}
	original := []repository.RepoChoice{{ProjectID: selected.ID, Branch: "main"}, kept, {ProjectID: selected.ID}}
	definition := workflowtest.Definition{
		ID: "project-transaction-workflow", Name: "Project transaction",
		Defaults: &workflowgraph.WorkflowDefaults{Repos: original},
	}
	if err := db.Create(&definition).Error; err != nil {
		t.Fatal(err)
	}

	assertRepos := func(db *gorm.DB, want []repository.RepoChoice) {
		t.Helper()
		var stored workflowtest.Definition
		if err := db.First(&stored, "id = ?", definition.ID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Defaults == nil || !slices.Equal(stored.Defaults.Repos, want) {
			t.Fatalf("workflow defaults = %+v, want repositories %+v", stored.Defaults, want)
		}
	}
	injectedErr := errors.New("project delete failed")
	failDelete := true
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:project_delete", func(tx *gorm.DB) {
		if tx.Statement.Table != "projects" {
			return
		}
		assertRepos(tx.Session(&gorm.Session{NewDB: true}), []repository.RepoChoice{kept})
		if failDelete {
			_ = tx.AddError(injectedErr)
		}
	}); err != nil {
		t.Fatal(err)
	}

	if err := projects.Delete(selected.ID); !errors.Is(err, injectedErr) {
		t.Fatalf("delete error = %v, want %v", err, injectedErr)
	}
	if _, err := projects.Get(selected.ID); err != nil {
		t.Fatalf("project was lost on rollback: %v", err)
	}
	assertRepos(db, original)

	failDelete = false
	if err := projects.Delete(selected.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err := projects.Lookup(selected.ID); err != nil || found {
		t.Fatalf("project still exists after commit: found = %t, err = %v", found, err)
	}
	assertRepos(db, []repository.RepoChoice{kept})
}
