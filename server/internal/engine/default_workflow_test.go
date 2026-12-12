package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

func defaultWorkflowGraph(t *testing.T) models.Graph {
	t.Helper()
	source, err := agentcatalog.DefaultWorkflowSource()
	if err != nil {
		t.Fatal(err)
	}
	var workflow models.ExportEnvelope
	if err := json.Unmarshal(source, &workflow); err != nil {
		t.Fatal(err)
	}
	// Onboarding stores the graph and Agent profiles separately. Attach the
	// built-in capabilities the engine would resolve at launch.
	for _, role := range agentcatalog.AllCreateTemplates() {
		node := workflow.Graph.FindNode(role.ID)
		if node == nil || models.AgentProfile(node.Config) != role.RoleLabelZH || role.Capabilities == nil {
			t.Fatalf("default node and Agent template disagree for %s", role.ID)
		}
		node.Caps = role.Capabilities
	}
	return workflow.Graph
}

func assertDefaultWorkflowVisits(t *testing.T, db *gorm.DB, runID string, failedReviews, rollbacks int, status models.RunStatus) []models.StateRun {
	t.Helper()
	var visits []models.StateRun
	if err := db.Where("run_id = ?", runID).Order("id").Find(&visits).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"input", "clarify"}
	for i := 0; i <= rollbacks; i++ {
		want = append(want, "implement", "test_review")
	}
	if status == models.RunStatusCompleted {
		want = append(want, "deliver", "output")
	}
	got := make([]string, 0, len(visits))
	for _, visit := range visits {
		got = append(got, visit.NodeID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("node visits = %v, want %v", got, want)
	}
	iterations := make(map[string]int)
	for _, visit := range visits {
		iterations[visit.NodeID]++
		wantStatus := models.NodeRunStatusCompleted
		if visit.NodeID == "test_review" && iterations[visit.NodeID] <= failedReviews {
			wantStatus = models.NodeRunStatusFailed
		}
		if visit.Iteration != iterations[visit.NodeID] || visit.Status != wantStatus {
			t.Errorf("%s visit %d = iteration %d, %s; want %s", visit.NodeID, iterations[visit.NodeID], visit.Iteration, visit.Status, wantStatus)
		}
	}
	return visits
}

func assertDefaultWorkflowOutput(t *testing.T, output models.StateRun, recheckSummary string) {
	t.Helper()
	want := []string{
		mcp.ClarifiedRequirementArtifactName, mcp.ImplementationResultArtifactName,
		mcp.TestResultArtifactName, mcp.ReviewArtifactName, mcp.MergeRequestArtifactName,
	}
	cards, ok := output.Outputs["outputCards"].([]any)
	if !ok || len(cards) != len(want) {
		t.Fatalf("output cards = %#v, want %v", output.Outputs["outputCards"], want)
	}
	for i, card := range cards {
		fields, ok := card.(map[string]any)
		snapshot, _ := fields["jsonSnapshot"].(string)
		if !ok || fields["status"] != string(cardStatusOK) || fields["structuredArtifactName"] != want[i] || !json.Valid([]byte(snapshot)) {
			t.Errorf("output card %d does not contain %s: %#v", i, want[i], card)
		}
		if want[i] == mcp.TestResultArtifactName && !strings.Contains(snapshot, recheckSummary) {
			t.Errorf("output did not use the successful recheck: %s", snapshot)
		}
	}
}

func fakeStructured(schema string) (name, body string) {
	switch schema {
	case models.SchemaPlan:
		return mcp.PlanArtifactName, `{"goals":[{"id":"g1","title":"目标","status":"done"}]}`
	case models.SchemaImplementationResult:
		return mcp.ImplementationResultArtifactName, `{"summary":"done"}`
	case models.SchemaResearch:
		return mcp.ResearchArtifactName, `{"summary":"researched","findings":[{"id":"r1","title":"f"}]}`
	case models.SchemaTestResult:
		return mcp.TestResultArtifactName, `{"summary":"tested","passed":1,"failed":0,"skipped":0}`
	case models.SchemaReview:
		return mcp.ReviewArtifactName, `{"summary":"reviewed","verdict":"approve"}`
	case models.SchemaMergeRequest:
		return mcp.MergeRequestArtifactName, `{"summary":"delivered","items":[{"repo":"app","sourceBranch":"feature/impl","targetBranch":"main","url":"https://example.com/app/pull/1","provider":"github","state":"created"}]}`
	}
	return "", ""
}

const fakePageHTML = "<!doctype html><html><head><style>body{color:red}</style></head><body><h1>demo</h1></body></html>"

// --- runtime.ReviewProvider (post-run ReAct review phase) --------------------
// The fake keeps a parked "session" per node id (a bool) so HasLiveSession is
// meaningful. ReviseInPlace re-writes the node's reserved structured product
// (like the agent rewriting it via set_*) and stays non-Done, mirroring the
// real provider's keep-editing turn.
