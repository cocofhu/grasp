package workflow_test

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestWorkflowServiceCRUDPublishRestore(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)

	if got := s.List(); len(got) != 0 {
		t.Fatalf("expected empty list, got %d", len(got))
	}
	if _, ok := s.Get("nope"); ok {
		t.Fatal("Get on missing should be false")
	}

	wf := &workflowtest.Definition{ID: "wf1", Name: "Demo", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatalf("create: %v", err)
	}
	if wf.Version != 1 || wf.Status() != "draft" {
		t.Fatalf("defaults wrong: v=%d status=%s", wf.Version, wf.Status())
	}

	// Rename is a content change: v2. A client-sent Version is ignored.
	wf.Name = "Demo v2"
	wf.Version = 0
	if err := s.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatalf("update: %v", err)
	}
	if wf.Version != 2 {
		t.Fatalf("version = %d, want 2", wf.Version)
	}

	got, ok := s.Get("wf1")
	if !ok || got.Name != "Demo v2" {
		t.Fatalf("get after update: %+v ok=%v", got, ok)
	}
	if len(s.List()) != 1 {
		t.Fatal("list should have one")
	}

	// Publish marks the head; no new version.
	pub, err := s.Publish("wf1")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if pub.Version != 2 || pub.PublishedVersion != 2 || pub.Status() != "published" {
		t.Fatalf("publish result: %+v", pub)
	}
	vs := s.Versions("wf1")
	if len(vs) != 2 || vs[0].Version != 2 || vs[0].PublishedAt == nil || vs[1].PublishedAt != nil {
		t.Fatalf("versions: %+v", vs)
	}
	if vs[0].Graph.Nodes != nil {
		t.Fatal("version list must not carry graphs")
	}

	// Publish missing.
	if _, err := s.Publish("ghost"); err == nil {
		t.Fatal("publish missing should error")
	}

	// Restore v1 appends v3 (draft), history untouched.
	rest, err := s.Restore("wf1", 1)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rest.Version != 3 || rest.PublishedVersion != 2 || rest.Status() != "draft" || rest.Name != "Demo" {
		t.Fatalf("restore result: v=%d pub=%d status=%s name=%s", rest.Version, rest.PublishedVersion, rest.Status(), rest.Name)
	}
	vs = s.Versions("wf1")
	if len(vs) != 3 || vs[0].Source != workflowapi.VersionSourceRestore || vs[0].RestoredFrom == nil || *vs[0].RestoredFrom != 1 {
		t.Fatalf("restore version row: %+v", vs[0])
	}
	if g, err := s.VersionGraph("wf1", 1); err != nil || len(g.Nodes) == 0 {
		t.Fatalf("VersionGraph for unpublished v1: %v", err)
	}
	if _, err := s.Restore("wf1", 99); err == nil {
		t.Fatal("restore missing version should error")
	}
	if _, err := s.Restore("ghost", 1); err == nil {
		t.Fatal("restore missing wf should error")
	}
}

func TestWorkflowPublishInvalidGraph(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	// A graph missing an output node fails Validate.
	bad := &workflowtest.Definition{ID: "bad", Name: "Bad", Graph: models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}},
	}}
	if err := s.Save((*workflowapi.Definition)(bad)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish("bad"); err == nil {
		t.Fatal("publish invalid graph should error")
	}
}

func TestWorkflowRejectsInvalidNodeIDsOnSaveAndPublish(t *testing.T) {
	for _, id := range []string{"", " \t", "out"} {
		db := databasetest.TemporarySQLite(t)
		s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
		bad := &workflowtest.Definition{ID: "bad", Name: "Bad", Version: 1, Graph: models.Graph{
			Nodes: []models.Node{{ID: id, Type: models.NodeTypeInput}, {ID: "out", Type: models.NodeTypeOutput}},
			Edges: []models.Edge{{ID: "next", Source: id, Target: "out"}},
		}}
		if err := s.Save((*workflowapi.Definition)(bad)); err == nil {
			t.Fatalf("saved invalid node ID %q", id)
		}
		// Bypass Save to simulate a draft stored by an older server.
		if err := db.Create(bad).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := s.Publish("bad"); err == nil {
			t.Fatalf("published invalid node ID %q", id)
		}
	}
}

func TestWorkflowNameValidation(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)

	wf1 := &workflowtest.Definition{ID: "wf1", Name: "Demo", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(wf1)); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"", "   ", "\t"} {
		err := s.Save((*workflowapi.Definition)(&workflowtest.Definition{ID: "wf-new", Name: name, Graph: workflowtest.ValidGraph()}))
		if !errors.Is(err, workflowapi.ErrEmptyWorkflowName) {
			t.Fatalf("name %q: want ErrEmptyWorkflowName, got %v", name, err)
		}
	}

	err := s.Save((*workflowapi.Definition)(&workflowtest.Definition{ID: "wf2", Name: "Demo", Graph: workflowtest.ValidGraph()}))
	if !errors.Is(err, workflowapi.ErrWorkflowNameExists) {
		t.Fatalf("duplicate: want ErrWorkflowNameExists, got %v", err)
	}

	wfDemo := &workflowtest.Definition{ID: "wf-demo", Name: "demo", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(wfDemo)); err != nil {
		t.Fatalf("case variant: %v", err)
	}

	wf1.Name = "Demo"
	if err := s.Save((*workflowapi.Definition)(wf1)); err != nil {
		t.Fatalf("self update: %v", err)
	}

	wf1.Name = "demo"
	if err := s.Save((*workflowapi.Definition)(wf1)); !errors.Is(err, workflowapi.ErrWorkflowNameExists) {
		t.Fatalf("rename conflict: want ErrWorkflowNameExists, got %v", err)
	}
}

func TestSuggestCopyName(t *testing.T) {
	cases := []struct {
		lang     lang.Tag
		source   string
		existing []string
		want     string
	}{
		{lang.ZH, "工作流 A", nil, "工作流 A 副本"},
		{lang.ZH, "工作流 A", []string{"工作流 A 副本"}, "工作流 A 副本(2)"},
		{lang.ZH, "工作流 A", []string{"工作流 A 副本", "工作流 A 副本(2)"}, "工作流 A 副本(3)"},
		{lang.ZH, "Demo", []string{"demo"}, "Demo 副本"},
		{lang.EN, "Demo", nil, "Demo copy"},
		{lang.EN, "Demo", []string{"Demo copy", "Demo copy (2)"}, "Demo copy (3)"},
	}
	for _, tc := range cases {
		got := workflow.SuggestCopyName(tc.lang, tc.source, tc.existing)
		if got != tc.want {
			t.Fatalf("SuggestCopyName(%s, %q, %v) = %q, want %q", tc.lang, tc.source, tc.existing, got, tc.want)
		}
	}
}

func TestWorkflowCopy(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)

	src := &workflowtest.Definition{
		ID: "wf-src", Name: "工作流 A", Description: "desc", NeedsRepo: true,
		Graph: workflowtest.ValidGraph(),
	}
	if err := s.Save((*workflowapi.Definition)(src)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish("wf-src"); err != nil {
		t.Fatal(err)
	}
	db.Create(&models.Run{ID: "run1", WorkflowID: "wf-src", Status: "completed"})

	suggested, sourceName, sourceID, err := s.CopyPreview(lang.ZH, "wf-src")
	if err != nil || suggested != "工作流 A 副本" || sourceName != "工作流 A" || sourceID != "wf-src" {
		t.Fatalf("CopyPreview: suggested=%q source=%q id=%q err=%v", suggested, sourceName, sourceID, err)
	}

	copied, err := s.Copy("wf-src", suggested)
	if err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if copied.ID == "wf-src" || copied.Name != suggested {
		t.Fatalf("copy identity: id=%s name=%s", copied.ID, copied.Name)
	}
	if copied.Status() != "draft" || copied.Version != 1 {
		t.Fatalf("copy defaults: status=%s version=%d", copied.Status(), copied.Version)
	}
	if copied.Description != "desc" || !copied.NeedsRepo {
		t.Fatalf("metadata not copied: %+v", copied)
	}
	if len(copied.Graph.Nodes) != len(src.Graph.Nodes) {
		t.Fatalf("graph not copied")
	}
	if copied.LastRunAt != nil {
		t.Fatal("LastRunAt should be zero")
	}

	var runCount int64
	db.Model(&models.Run{}).Where("workflow_id = ?", copied.ID).Count(&runCount)
	if runCount != 0 {
		t.Fatalf("runs copied: %d", runCount)
	}
	var verCount int64
	db.Model(&workflowtest.Version{}).Where("workflow_id = ?", copied.ID).Count(&verCount)
	if verCount != 1 {
		t.Fatalf("copy should start with its own v1 only, got %d versions", verCount)
	}

	suggested2, _, _, err := s.CopyPreview(lang.ZH, "wf-src")
	if err != nil || suggested2 != "工作流 A 副本(2)" {
		t.Fatalf("CopyPreview second: %q err=%v", suggested2, err)
	}

	if _, err := s.Copy("wf-src", suggested); !errors.Is(err, workflowapi.ErrWorkflowNameExists) {
		t.Fatalf("duplicate copy name: %v", err)
	}

	if _, _, _, err := s.CopyPreview(lang.ZH, "ghost"); !errors.Is(err, workflowapi.ErrWorkflowNotFound) {
		t.Fatalf("CopyPreview missing: %v", err)
	}
}

func TestWorkflowDeleteCascades(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, workflowtest.NewRemoval(db).RemoveWorkflow)
	wf := &workflowtest.Definition{ID: "wf", Name: "W", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish("wf"); err != nil {
		t.Fatal(err)
	}
	// Seed a run and dependent records.
	db.Create(&models.Run{ID: "r1", WorkflowID: "wf", ExecutionVersion: models.RunExecutionSession, Status: "completed"})
	db.Create(&models.StateRun{RunID: "r1", NodeID: "n"})
	db.Create(&models.RunVariable{RunID: "r1", Name: "x"})
	db.Create(&models.Artifact{ID: "a1", RunID: "r1", Name: "doc"})

	if err := s.Delete("wf"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := s.Get("wf"); ok {
		t.Fatal("workflow should be gone")
	}
	var n int64
	db.Model(&models.Run{}).Where("workflow_id = ?", "wf").Count(&n)
	if n != 0 {
		t.Fatalf("runs not cascaded: %d", n)
	}
	db.Model(&models.Artifact{}).Where("run_id = ?", "r1").Count(&n)
	if n != 0 {
		t.Fatalf("artifacts not cascaded: %d", n)
	}
	db.Model(&workflowtest.Version{}).Where("workflow_id = ?", "wf").Count(&n)
	if n != 0 {
		t.Fatalf("versions not cascaded: %d", n)
	}
}

func TestWorkflowRejectsSuccessCycleOnSaveAndPublish(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	wf := &workflowtest.Definition{ID: "cycle", Name: "Cycle", Version: 1, Graph: models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "a", Type: "agent"}, {ID: "b", Type: "agent"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{Source: "in", Target: "a"}, {Source: "a", Target: "b"}, {Source: "b", Target: "a"}},
	}}
	if err := s.Save((*workflowapi.Definition)(wf)); err == nil {
		t.Fatal("saved a success cycle")
	}
	if err := db.Create(wf).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(wf.ID); err == nil {
		t.Fatal("published a legacy success cycle")
	}
}
