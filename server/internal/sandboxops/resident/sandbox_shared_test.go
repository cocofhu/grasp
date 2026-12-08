package resident

import (
	"encoding/json"
	"testing"

	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"

	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/preview/previewtest"

	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
)

func TestRunNodeSandboxRowSharedFallback(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)

	own := runtimeInfo("grasp-sb-own")
	s.RegisterRunRegistration(own)
	if _, err := sandboxrecords.ReadRunNode(db, own.RunID, "other"); err == nil {
		t.Fatal("per-node run fell back to another node's sandbox")
	}

	shared := runtimeInfo("grasp-sb-shared")
	shared.RunID, shared.NodeID, shared.Shared = "run-shared", "n2", true
	s.RegisterRunRegistration(shared)
	var row models.Sandbox
	db.Where("name = ?", shared.Name).First(&row)
	if !row.Shared || row.NodeID != "n2" {
		t.Fatalf("shared row = %+v", row)
	}
	got, err := sandboxrecords.ReadRunNode(db, "run-shared", "n1")
	if err != nil || got.Name != shared.Name {
		t.Fatalf("fallback = %+v, %v", got, err)
	}
	if name, ok := previewtest.New(db, nil, preview.Options{}).SandboxForRunNode("run-shared", "n1"); !ok || name != shared.Name {
		t.Fatalf("preview lookup = %q %v", name, ok)
	}
	if _, err := sandboxrecords.ReadRunNode(db, "", "n1"); err == nil {
		t.Fatal("empty run id matched")
	}

	// A later node re-registering moves the row to it (one row per container).
	shared.NodeID = "n3"
	s.RegisterRunRegistration(shared)
	var n int64
	db.Model(&models.Sandbox{}).Where("run_id = ?", "run-shared").Count(&n)
	if n != 1 {
		t.Fatalf("shared rows = %d", n)
	}
}

func TestSaveAcceptsLegacySandboxModeDefaults(t *testing.T) {
	db := newTestDB(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	var defaults models.WorkflowDefaults
	if err := json.Unmarshal([]byte(`{"inheritWorkspace":true,"variables":[],"sandbox":{"mode":"per_node"}}`), &defaults); err != nil {
		t.Fatal(err)
	}
	wf := &workflowtest.Definition{ID: "wf-legacy", Name: "Legacy", Graph: workflowtest.ValidGraph(), Defaults: &defaults}
	if err := s.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get(wf.ID)
	if !ok || got.Defaults == nil {
		t.Fatalf("defaults = %+v", got.Defaults)
	}
}
