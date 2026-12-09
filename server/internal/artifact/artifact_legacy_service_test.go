package artifact_test

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestArtifactService(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&workflowtest.Definition{ID: "wf", Name: "WF"})
	db.Create(&models.Run{ID: "r1", WorkflowID: "wf", WorkflowName: "WF"})
	s := artifact.NewLegacyService(db)

	id, err := s.Save("r1", "n1", "doc", "markdown", "hello")
	if err != nil || id == "" {
		t.Fatalf("save: %v id=%s", err, id)
	}
	// Idempotent replace by name.
	id2, err := s.Save("r1", "n2", "doc", "markdown", "updated")
	if err != nil || id2 != id {
		t.Fatalf("replace should keep id: %s vs %s", id2, id)
	}
	content, ok := s.Get("r1", "doc")
	if !ok || content != "updated" {
		t.Fatalf("get: %q %v", content, ok)
	}
	if _, ok := s.Get("r1", "missing"); ok {
		t.Fatal("missing artifact")
	}

	s.Save("r1", "n1", "second", "text", "x")
	if len(s.List("r1")) != 2 {
		t.Fatal("list scoped to run")
	}
	if len(s.ByRun("r1")) != 2 {
		t.Fatal("byrun")
	}
	for _, a := range s.ByRun("r1") {
		if a.Content != "" {
			t.Fatalf("ByRun should omit Content, got %q for %s", a.Content, a.Name)
		}
		if a.Name == "" || a.SizeBytes == 0 {
			t.Fatalf("ByRun meta incomplete: %+v", a)
		}
	}
	all, total := s.AllPage(artifactapi.Filter{}, 1, 10)
	if total != 2 || len(all) != 2 {
		t.Fatal("all")
	}
	for _, a := range all {
		if a.Content != "" {
			t.Fatalf("All should omit Content, got %q for %s", a.Content, a.Name)
		}
		if a.Name == "" || a.SizeBytes == 0 {
			t.Fatalf("All meta incomplete: %+v", a)
		}
	}
	rec, ok := s.GetByID(id)
	if !ok || rec.WorkflowName != "WF" {
		t.Fatalf("getbyid: %+v %v", rec, ok)
	}
	if rec.Content != "updated" {
		t.Fatalf("GetByID should include Content, got %q", rec.Content)
	}
	if _, ok := s.GetByID("ghost"); ok {
		t.Fatal("missing id")
	}
}

func TestArtifactServiceDeleteByID(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := artifact.NewLegacyService(db)
	db.Create(&workflowtest.Definition{ID: "wf", Name: "WF"})

	if err := s.DeleteByID("ghost"); !errors.Is(err, artifact.ErrNotFound) {
		t.Fatalf("missing id: %v", err)
	}

	for _, status := range []string{"completed", "failed", "cancelled"} {
		runID := "r-" + status
		db.Create(&models.Run{ID: runID, Status: models.RunStatus(status), WorkflowID: "wf", WorkflowName: "WF"})
		artID, err := s.Save(runID, "n1", "doc-"+status, "text", "body")
		if err != nil {
			t.Fatalf("save %s: %v", status, err)
		}
		if err := s.DeleteByID(artID); err != nil {
			t.Fatalf("delete terminal %s: %v", status, err)
		}
		if _, ok := s.GetByID(artID); ok {
			t.Fatalf("artifact %s should be gone after delete", artID)
		}
		if _, ok := s.Get(runID, "doc-"+status); ok {
			t.Fatalf("Get should miss deleted %s", status)
		}
	}

	for _, status := range []string{"running", "waiting_human"} {
		runID := "r-" + status
		db.Create(&models.Run{ID: runID, Status: models.RunStatus(status), WorkflowID: "wf"})
		artID, err := s.Save(runID, "n1", "keep", "text", "x")
		if err != nil {
			t.Fatalf("save %s: %v", status, err)
		}
		if err := s.DeleteByID(artID); !errors.Is(err, artifact.ErrRunNotTerminal) {
			t.Fatalf("non-terminal %s: %v", status, err)
		}
		if _, ok := s.GetByID(artID); !ok {
			t.Fatalf("artifact must remain for non-terminal %s", status)
		}
	}

	// Same-name Save after hard delete creates a new id.
	db.Create(&models.Run{ID: "r-rewrite", Status: "completed", WorkflowID: "wf"})
	oldID, err := s.Save("r-rewrite", "n1", "doc", "text", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByID(oldID); err != nil {
		t.Fatal(err)
	}
	newID, err := s.Save("r-rewrite", "n1", "doc", "text", "v2")
	if err != nil {
		t.Fatal(err)
	}
	if newID == oldID {
		t.Fatal("Save after delete should allocate a new id")
	}
	content, ok := s.Get("r-rewrite", "doc")
	if !ok || content != "v2" {
		t.Fatalf("rewrite get: %q %v", content, ok)
	}
}
