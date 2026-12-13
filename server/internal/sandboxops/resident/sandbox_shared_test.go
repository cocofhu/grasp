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
	own := models.Sandbox{Name: "grasp-sb-own", RunID: "historical", NodeID: "impl", Purpose: models.SandboxPurposeRun}
	if err := db.Create(&own).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := sandboxrecords.ReadRunNode(db, own.RunID, "other"); err == nil {
		t.Fatal("per-node run fell back to another node's sandbox")
	}

	shared := models.Sandbox{Name: "grasp-sb-shared", RunID: "run-shared", NodeID: "n2", Shared: true, Purpose: models.SandboxPurposeRun}
	if err := db.Create(&shared).Error; err != nil {
		t.Fatal(err)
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
