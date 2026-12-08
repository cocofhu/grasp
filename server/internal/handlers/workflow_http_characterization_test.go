package handlers_test

import (
	"net/http"
	"testing"
	"time"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
)

func TestM4WorkflowHTTPContract(t *testing.T) {
	hn := newHarness(t)
	c := newM4HTTPContract(t, hn)
	stamp := time.Date(2025, time.January, 2, 13, 0, 0, 0, time.UTC)
	publishedAt := stamp.Add(time.Minute)
	draftAt := stamp.Add(time.Hour)
	published := models.Graph{Language: "en", Nodes: []models.Node{
		{ID: "in", Type: models.NodeTypeInput, Label: "Published input"},
		{ID: "out", Type: models.NodeTypeOutput, Label: "Published output"},
	}, Edges: []models.Edge{{ID: "edge", Source: "in", Target: "out"}}}
	draft := models.Graph{Language: "zh-CN", Nodes: []models.Node{
		{ID: "in", Type: models.NodeTypeInput, Label: "Draft input"},
		{ID: "out", Type: models.NodeTypeOutput, Label: "Draft output"},
	}, Edges: []models.Edge{{ID: "edge", Source: "in", Target: "out"}}}
	const id = "m4-workflow"
	seedM4HTTPRows(t, hn,
		&workflowtest.Definition{ID: id, Name: "Draft name", Description: "Latest edits", Graph: draft,
			Version: 2, PublishedVersion: 1, ShowOnHome: true, NeedsRepo: true, CreatedAt: stamp, UpdatedAt: draftAt},
		&workflowtest.Version{WorkflowID: id, Version: 1, Name: "Published name", Description: "Review baseline", Graph: published,
			NodeCount: 2, Source: workflowapi.VersionSourceSave, CreatedAt: stamp, PublishedAt: &publishedAt},
		&workflowtest.Version{WorkflowID: id, Version: 2, Name: "Draft name", Description: "Latest edits", Graph: draft,
			NodeCount: 2, Source: workflowapi.VersionSourceSave, CreatedAt: draftAt},
	)
	const workflows = "/api/workflows"
	const path = workflows + "/" + id
	c.request("list", http.MethodGet, workflows, nil, http.StatusOK)
	c.request("get_with_published_snapshot", http.MethodGet, path, nil, http.StatusOK)
	c.request("get_missing", http.MethodGet, workflows+"/missing", nil, http.StatusNotFound)
	c.request("versions", http.MethodGet, path+"/versions", nil, http.StatusOK)
	c.request("published_graph", http.MethodGet, path+"/versions/1/graph", nil, http.StatusOK)
	c.request("invalid_version", http.MethodGet, path+"/versions/invalid/graph", nil, http.StatusBadRequest)
	c.request("missing_version", http.MethodGet, path+"/versions/99/graph", nil, http.StatusNotFound)
	before := time.Now()
	restored := c.request("restore", http.MethodPost, path+"/versions/1/restore", nil, http.StatusOK)
	after := time.Now()
	var current workflowtest.Definition
	if err := hn.db.First(&current, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	m4HTTPRequestTime(t, restored, "updatedAt", current.UpdatedAt, before, after)
	var rev workflowtest.Version
	if err := hn.db.First(&rev, "workflow_id = ? AND version = ?", id, 3).Error; err != nil {
		t.Fatal(err)
	}
	if current.Version != 3 || current.PublishedVersion != 1 || rev.Source != workflowapi.VersionSourceRestore || rev.RestoredFrom == nil || *rev.RestoredFrom != 1 {
		t.Fatalf("restored workflow version %d, published %d, restored revision %+v", current.Version, current.PublishedVersion, rev)
	}
	c.assertGolden("workflow_m4_http_contract.json")
}
