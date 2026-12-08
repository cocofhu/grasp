package services

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

func TestWorkspaceMissingRowReportsError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewWorkspaceService(db)
	if ws, err := svc.Workspace(); err != nil || ws.ID != models.WorkspaceID {
		t.Fatalf("%+v %v", ws, err)
	}
	if err = db.Delete(&models.Workspace{}, "id = ?", models.WorkspaceID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Workspace(); !errors.Is(err, workspaceapi.ErrWorkspaceMissing) {
		t.Fatal(err)
	}
}

func TestWorkflowCatalogNeverLoadsGraphOrDefaults(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	wf := workflowtest.Definition{ID: "catalog", Name: "Draft", Version: 2, PublishedVersion: 1, Graph: models.Graph{Variables: []models.Variable{{Name: "secret", Value: "sensitive"}}}, Defaults: &models.WorkflowDefaults{Variables: []models.WorkspaceVariable{{Name: "token", Value: "sensitive", Secret: true}}}}
	if err = db.Create(&wf).Error; err != nil {
		t.Fatal(err)
	}
	rows := workflow.New(db, project.New(db, nil, workflow.ClearProjectDefaults), nil, nodereg.ValidateNodeTypes).Catalog()
	if len(rows) != 1 || rows[0].Status() != "draft" || len(rows[0].Graph.Variables) != 0 || rows[0].Defaults != nil {
		t.Fatalf("catalog = %+v", rows)
	}
}

func TestWorkflowDefaultsCannotExposeMaskedSecretWhenClearingFlag(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "workflow-secret.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := workflow.New(db, project.New(db, nil, workflow.ClearProjectDefaults), nil, nodereg.ValidateNodeTypes)
	wf := workflowtest.Definition{ID: "secret-defaults", Name: "Secret defaults", Defaults: &models.WorkflowDefaults{Variables: []models.WorkspaceVariable{{Name: "TOKEN", Type: "string", Secret: true, Value: "private-token"}}}}
	if err := svc.Save((*workflowapi.Definition)(&wf)); err != nil {
		t.Fatal(err)
	}
	wf.Defaults.Variables = workspace.MaskedWorkspaceVars(wf.Defaults.Variables)
	wf.Defaults.Variables[0].Secret = false
	if err := svc.Save((*workflowapi.Definition)(&wf)); !errors.Is(err, workspaceapi.ErrSecretPlaceholderOnPublicValue) {
		t.Fatalf("masked secret was exposed: %v", err)
	}
	wf.Defaults.Variables[0].Value = ""
	if err := svc.Save((*workflowapi.Definition)(&wf)); err != nil {
		t.Fatal(err)
	}
	stored, ok := svc.Get(wf.ID)
	if !ok || stored.Defaults.Variables[0].Secret || stored.Defaults.Variables[0].Value != "" {
		t.Fatalf("clearing secret restored its private value: %+v", stored.Defaults)
	}
}
