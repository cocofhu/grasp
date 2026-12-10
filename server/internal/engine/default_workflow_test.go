package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
	"gorm.io/gorm"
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
		if node == nil || agentProfile(node) != role.RoleLabelZH || role.Capabilities == nil {
			t.Fatalf("default node and Agent template disagree for %s", role.ID)
		}
		node.Caps = role.Capabilities
	}
	return workflow.Graph
}

func defaultWorkflowReviewProducts(graph models.Graph, failures int, recheckSummary string) []string {
	var failedReviewProducts, passedReviewProducts []string
	for _, write := range graph.FindNode("test_review").Caps.Writes {
		_, body := fakeStructured(write.Schema)
		failed, passed := body, body
		if write.Schema == models.SchemaTestResult {
			failed = `{"summary":"implementation test failed","passed":0,"failed":1,"cases":[{"name":"smoke","status":"failed"}]}`
			passed = `{"summary":"` + recheckSummary + `","passed":1,"failed":0,"cases":[{"name":"smoke","status":"passed"}],` +
				`"plan_coverage":[{"plan_id":"g1","passed":true,"evidence":"smoke passed","cases":["smoke"]}]}`
		}
		failedReviewProducts = append(failedReviewProducts, failed)
		passedReviewProducts = append(passedReviewProducts, passed)
	}
	return append(slices.Repeat(failedReviewProducts, failures), passedReviewProducts...)
}

func TestDefaultWorkflowReviewAndDelivery(t *testing.T) {
	graph := defaultWorkflowGraph(t)
	const recheckSummary = "healthcheck passed"
	for _, tc := range []struct {
		name          string
		failedReviews int
		rollbacks     int
		status        models.RunStatus
	}{
		{name: "repair and deliver", failedReviews: 1, rollbacks: 1, status: models.RunStatusCompleted},
		{name: "exhaust rollback", failedReviews: 4, rollbacks: 3, status: models.RunStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng, db, provider := setupEngineGraphP(t, graph)
			provider.reactPending = 1
			products := defaultWorkflowReviewProducts(graph, tc.failedReviews, recheckSummary)
			provider.structuredBodySeq = map[string][]string{"test_review": products}

			runID := confirmDefaultWorkflow(t, eng, db)
			waitRunStatus(t, db, runID, string(tc.status))
			waitAdmissionUntil(t, func() bool { return !eng.isExecuting(runID) }, waitPollTimeout)

			var stored models.Run
			if err := db.Take(&stored, "id = ?", runID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Attempt != tc.rollbacks {
				t.Fatalf("recorded %d rollbacks, want %d", stored.Attempt, tc.rollbacks)
			}
			visits := assertDefaultWorkflowVisits(t, db, runID, tc.failedReviews, tc.rollbacks, tc.status)
			if tc.status == models.RunStatusCompleted {
				assertDefaultWorkflowOutput(t, visits[len(visits)-1], recheckSummary)
			}
			if tc.status == models.RunStatusFailed {
				if _, ok := eng.store.Get(runID, runmodule.RunErrorArtifactName); !ok {
					t.Fatal("terminal failure did not write the run error artifact")
				}
			}
		})
	}
}

func confirmDefaultWorkflow(t *testing.T, eng *Engine, db *gorm.DB) string {
	t.Helper()
	const request = "Add a health check"
	run, err := eng.StartRunWithFirstMessage("wf", nil, string(models.TriggerManual), "", nil, nil, "", &models.CompositeText{Text: request}, LaunchChoice{})
	if err != nil {
		t.Fatal(err)
	}
	waitApproveReady(t, eng, db, run.ID, "clarify")
	var conversation models.ReactConversation
	if err := db.Where("run_id = ? AND node_id = ?", run.ID, "clarify").Take(&conversation).Error; err != nil {
		t.Fatal(err)
	}
	if len(conversation.Messages) != 2 || conversation.Messages[0].Role != models.ReactMessageRoleHuman ||
		conversation.Messages[0].Text != request || len(conversation.Messages[1].Questions) == 0 {
		t.Fatalf("want the opening message followed by a clarification question, got %+v", conversation.Messages)
	}
	if err := eng.ReactReply(run.ID, "clarify", "Return OK on /healthz", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	waitApproveReady(t, eng, db, run.ID, "clarify")
	for _, name := range []string{mcp.ClarifiedRequirementArtifactName, mcp.PlanArtifactName} {
		if _, ok := eng.store.Get(run.ID, name); !ok {
			t.Fatalf("clarification did not write %s before confirmation", name)
		}
	}
	var implementVisits int64
	if err := db.Model(&models.StateRun{}).Where("run_id = ? AND node_id = ?", run.ID, "implement").Count(&implementVisits).Error; err != nil {
		t.Fatal(err)
	}
	if implementVisits != 0 {
		t.Fatal("implementation started before the user confirmed clarification")
	}
	if err := eng.ReactReply(run.ID, "clarify", "Proceed with the plan", nil, nil, true); err != nil {
		t.Fatal(err)
	}
	return run.ID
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
