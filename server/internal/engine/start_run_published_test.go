package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func TestStartRunFromPublishedUsesPublishedVersionNotHead(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)
	defer p.ReleaseAll()

	published := slowGraph()
	published.Language = "en"
	published.Nodes[0].Label = "published v1"
	if err := db.Where("workflow_id = ?", "wf").Delete(&workflowtest.Version{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&workflowtest.Version{WorkflowID: "wf", Version: 1, Graph: published}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&workflowtest.Version{WorkflowID: "wf", Version: 2, Graph: slowGraph()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&workflowtest.Definition{}).Where("id = ?", "wf").
		Updates(map[string]any{"version": 2, "published_version": 1}).Error; err != nil {
		t.Fatal(err)
	}

	run, err := eng.StartRunFromPublished("wf", nil, "", nil, nil)
	if err != nil {
		t.Fatalf("StartRunFromPublished: %v", err)
	}
	if run.WorkflowVersion != 1 || run.Graph.Nodes[0].Label != "published v1" {
		t.Fatalf("api run used v%d label=%q, want published v1", run.WorkflowVersion, run.Graph.Nodes[0].Label)
	}
	if got := run.Graph.FindNode("work").Language; got != "en" {
		t.Fatalf("API run language = %q, want en from published graph", got)
	}
	run, err = eng.StartRunFromPublishedWithFirstMessage("wf", nil, "manual", "", nil, nil, "", nil, LaunchChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if got := run.Graph.FindNode("work").Language; got != "en" {
		t.Fatalf("published launch language = %q, want en", got)
	}

	if err := db.Model(&workflowtest.Definition{}).Where("id = ?", "wf").Update("published_version", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := eng.StartRunFromPublished("wf", nil, "", nil, nil); err == nil {
		t.Fatal("unpublished workflow must be rejected")
	}
}

func TestRunLanguageStaysPinnedAfterAgentEdit(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 3)
	defer p.ReleaseAll()
	agents := agentcatalogtest.New(t.TempDir())
	eng.SetAgents(agents)
	agent := agentapi.Agent{Name: "t", AcpBackend: clicatalog.BackendCursor, Capabilities: capsPlain, Language: "en"}
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	run, err := eng.StartRunWithFirstMessage("wf", nil, "manual", "", nil, nil, "", nil, LaunchChoice{})
	if err != nil {
		t.Fatal(err)
	}
	want := lang.EN
	if got := eng.nodeLanguageOf(run.ID, "work"); got != want {
		t.Fatalf("active language = %q, want %q", got, want)
	}
	waitUntil(t, func() bool { return p.language(run.ID, "work") != "" })
	if got := p.language(run.ID, "work"); got != want {
		t.Fatalf("provider request language = %q, want %q", got, want)
	}
	agent.Language = "zh-CN"
	if err := agents.Save(agent); err != nil {
		t.Fatal(err)
	}
	var stored models.Run
	if err := db.First(&stored, "id = ?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got := stored.Graph.FindNode("work").Language; got != string(want) {
		t.Fatalf("persisted language after edit = %q, want %q", got, want)
	}
	if got := eng.nodeLanguageOf(run.ID, "work"); got != want {
		t.Fatalf("active language after edit = %q, want %q", got, want)
	}
	newRun, err := eng.StartRun("wf", nil, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if got := newRun.Graph.FindNode("work").Language; got != "zh-CN" {
		t.Fatalf("new run language = %q, want zh-CN", got)
	}
}

func TestStartRunRejectsUnusablePublishedOutlets(t *testing.T) {
	for _, tc := range []struct {
		node, handle string
		kind         models.EdgeKind
	}{
		{"input", "", models.EdgeRollback}, {"test_review", "pass", models.EdgeRollback}, {"test_review", "fail", models.EdgeSuccess},
	} {
		t.Run(tc.node+tc.handle, func(t *testing.T) {
			graph := defaultWorkflowGraph(t)
			eng, db := setupEngineGraph(t, graph)
			found := false
			for i, edge := range graph.Edges {
				if edge.Source == tc.node && edge.SourceHandle == tc.handle {
					graph.Edges[i].Kind = tc.kind
					found = true
				}
			}
			if !found {
				t.Fatal("missing fixture edge")
			}
			requireStep(t, db.Model(&workflowtest.Version{}).Where("workflow_id = ?", "wf").Select("Graph").Updates(workflowtest.Version{Graph: graph}).Error)
			if run, err := eng.StartRunFromPublished("wf", nil, "manual", nil, nil); err == nil || run != nil {
				t.Fatal("launched unusable route")
			}
			var count int64
			requireStep(t, db.Model(&models.Run{}).Count(&count).Error)
			if count != 0 {
				t.Fatal("invalid launch created a run")
			}
		})
	}
}
