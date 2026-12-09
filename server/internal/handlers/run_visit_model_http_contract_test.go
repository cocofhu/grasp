package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

const (
	visitWireAgent     = "visit-planner"
	visitWireGroup     = "visit-official"
	visitWirePrimary   = "gpt-6.2-sol"
	visitWireAuxiliary = "gpt-6.2-astra"
)

func TestM4RunVisitModelHTTPContract(t *testing.T) {
	const runID, nodeID = "visit-contract", "clarify"
	hn := newHarness(t)
	older := seedVisitWireRun(t, hn, runID, nodeID)
	seedDirectPreview(t, hn, runID, nodeID)
	session := redeem(t, hn, issueSessionTicket(t, hn, runID, nodeID))
	token, _ := session["token"].(string)
	if token == "" {
		t.Fatal("owner embed session has no token")
	}

	current := models.ReactConversation{
		RunID: runID, NodeID: nodeID, Iteration: 1, ModelNotice: apperr.ModelSwitchFailed,
	}
	another := models.ReactConversation{
		RunID: runID, NodeID: nodeID, Iteration: 2, CurrentModelSet: true,
		CurrentConfigurationID: visitWireGroup, CurrentModelID: "legacy <model> & selection",
	}
	ended := models.ReactConversation{
		RunID: runID, NodeID: nodeID, Iteration: 3, Done: true, CurrentModelSet: true,
		CurrentConfigurationID: visitWireGroup, CurrentModelID: visitWireAuxiliary,
	}
	seedM4HTTPRows(t, hn, &current, &another, &ended)
	untouched := []models.ReactConversation{
		readVisitWireConversation(t, hn, older.ID),
		readVisitWireConversation(t, hn, another.ID),
		readVisitWireConversation(t, hn, ended.ID),
	}

	contract := newM4HTTPContract(t, hn)
	path := "/runs/" + runID + "/nodes/" + nodeID + "/model"
	browser, embed := "/api"+path, "/embed-api"+path
	browserRequest := func(name, method, suffix string, body any, status int) {
		contract.request("browser_"+name, method, browser+suffix, body, status)
	}
	embedRequest := func(name, method, suffix string, body any, status int) {
		contract.record("embed_"+name, hn.doEmbed(method, embed+suffix, body, bearerHeader(token)), status)
	}

	browserRequest("get_default_uses_latest_row", http.MethodGet, "", nil, http.StatusOK)
	browserRequest("get_zero_iteration", http.MethodGet, "?iteration=0", nil, http.StatusOK)
	browserRequest("get_negative_iteration", http.MethodGet, "?iteration=-5", nil, http.StatusOK)
	browserRequest("get_nonnumeric_iteration", http.MethodGet, "?iteration=oops", nil, http.StatusOK)
	browserRequest("get_positive_overflow_iteration", http.MethodGet, "?iteration=999999999999999999999999", nil, http.StatusNotFound)
	browserRequest("get_another_visit", http.MethodGet, "?iteration=2", nil, http.StatusOK)
	browserRequest("get_missing_visit", http.MethodGet, "?iteration=9", nil, http.StatusNotFound)
	browserRequest("get_ended_visit", http.MethodGet, "?iteration=3", nil, http.StatusOK)
	contract.request("browser_get_missing_run", http.MethodGet,
		"/api/runs/missing/nodes/"+nodeID+"/model", nil, http.StatusNotFound)

	contract.record("browser_get_without_session", hn.doWithCookie(http.MethodGet, browser, nil, ""), http.StatusUnauthorized)
	crossOrigin := httptest.NewRequest(http.MethodPost, browser, strings.NewReader(`{}`))
	crossOrigin.Header.Set("Content-Type", "application/json")
	crossOrigin.Header.Set("Origin", "https://other.example.test")
	crossOrigin.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	crossOriginResponse := httptest.NewRecorder()
	hn.r.ServeHTTP(crossOriginResponse, crossOrigin)
	contract.record("browser_post_cross_origin", crossOriginResponse, http.StatusForbidden)

	contract.record("embed_get_without_token", hn.doEmbed(http.MethodGet, embed, nil, nil), http.StatusUnauthorized)
	contract.record("embed_post_with_browser_cookie_only", hn.do(http.MethodPost, embed, map[string]any{}), http.StatusUnauthorized)
	contract.record("embed_get_cross_node", hn.doEmbed(http.MethodGet, "/embed-api/runs/"+runID+"/nodes/no-agent/model",
		nil, bearerHeader(token)), http.StatusUnauthorized)
	contract.record("embed_post_cross_run", hn.doEmbed(http.MethodPost, "/embed-api/runs/missing/nodes/"+nodeID+"/model",
		map[string]any{"modelId": visitWireAuxiliary}, bearerHeader(token)), http.StatusUnauthorized)
	embedRequest("get_nonnumeric_iteration", http.MethodGet, "?iteration=oops", nil, http.StatusOK)
	embedRequest("get_missing_visit", http.MethodGet, "?iteration=9", nil, http.StatusNotFound)
	embedRequest("post_missing_visit", http.MethodPost, "", map[string]any{"iteration": 9}, http.StatusNotFound)
	embedRequest("post_ended_visit", http.MethodPost, "", map[string]any{"iteration": 3}, http.StatusConflict)

	browserRequest("post_invalid_iteration_type", http.MethodPost, "", map[string]any{"iteration": "1"}, http.StatusBadRequest)
	contract.request("browser_post_missing_run", http.MethodPost,
		"/api/runs/missing/nodes/"+nodeID+"/model", map[string]any{}, http.StatusNotFound)
	contract.request("browser_post_missing_node", http.MethodPost,
		"/api/runs/"+runID+"/nodes/missing/model", map[string]any{}, http.StatusNotFound)
	contract.request("browser_post_missing_agent", http.MethodPost,
		"/api/runs/"+runID+"/nodes/no-agent/model", map[string]any{}, http.StatusBadRequest)
	browserRequest("post_missing_visit", http.MethodPost, "", map[string]any{"iteration": 9}, http.StatusNotFound)
	browserRequest("post_ended_visit", http.MethodPost, "", map[string]any{"iteration": 3}, http.StatusConflict)

	browserRequest("post_negative_iteration_selects_auxiliary", http.MethodPost, "", map[string]any{
		"iteration": -4, "configurationId": " " + visitWireGroup + " ", "modelId": " " + visitWireAuxiliary + " ",
		"reasoningEffort": " high ", "serviceTier": " fast ",
	}, http.StatusOK)
	saved := readVisitWireConversation(t, hn, current.ID)
	if !saved.CurrentModelSet || saved.CurrentConfigurationID != visitWireGroup || saved.CurrentModelID != visitWireAuxiliary ||
		saved.CurrentReasoningEffort != "high" || saved.CurrentServiceTier != "fast" || saved.ModelNotice != "" || saved.AppliedModelSet {
		t.Fatalf("stored browser selection = %+v", saved)
	}
	browserRequest("get_saved_selection", http.MethodGet, "", nil, http.StatusOK)
	embedRequest("get_browser_selection", http.MethodGet, "", nil, http.StatusOK)

	browserRequest("post_unbound_group", http.MethodPost, "", map[string]any{"configurationId": "not-bound"}, http.StatusBadRequest)
	embedRequest("post_unbound_model", http.MethodPost, "", map[string]any{"modelId": "not-bound"}, http.StatusBadRequest)
	browserRequest("post_unsupported_effort", http.MethodPost, "", map[string]any{"reasoningEffort": "unsupported"}, http.StatusBadRequest)
	embedRequest("post_unsupported_tier", http.MethodPost, "", map[string]any{"serviceTier": "unsupported"}, http.StatusBadRequest)
	if got := readVisitWireConversation(t, hn, current.ID); !reflect.DeepEqual(got, saved) {
		t.Fatalf("a rejected selection changed the visit row: got %+v, want %+v", got, saved)
	}

	embedRequest("post_zero_iteration_resets_tier_only", http.MethodPost, "", map[string]any{"iteration": 0, "serviceTier": ""}, http.StatusOK)
	embedRequest("get_saved_tier_reset", http.MethodGet, "", nil, http.StatusOK)
	embedRequest("post_omitted_iteration_selects_primary", http.MethodPost, "", map[string]any{
		"configurationId": "", "modelId": " " + visitWirePrimary + " ", "reasoningEffort": "",
	}, http.StatusOK)
	browserRequest("get_embed_selection", http.MethodGet, "?iteration=1", nil, http.StatusOK)
	embedRequest("get_saved_primary", http.MethodGet, "", nil, http.StatusOK)
	browserRequest("get_another_visit_after_writes", http.MethodGet, "?iteration=2", nil, http.StatusOK)

	saved.CurrentModelID, saved.CurrentReasoningEffort, saved.CurrentServiceTier = "", "", ""
	if got := readVisitWireConversation(t, hn, current.ID); !reflect.DeepEqual(got, saved) {
		t.Fatalf("stored Embed selection = %+v, want %+v", got, saved)
	}
	for _, before := range untouched {
		if got := readVisitWireConversation(t, hn, before.ID); !reflect.DeepEqual(got, before) {
			t.Fatalf("selection changed conversation %d: got %+v, want %+v", before.ID, got, before)
		}
	}

	captureActiveVisitModel(t, contract)
	contract.assertGolden("run_visit_model_m4_contract.json")
}

func seedVisitWireRun(t *testing.T, hn *harness, runID, nodeID string) models.ReactConversation {
	t.Helper()
	seedInboxClarify(t, hn, runID, nodeID)
	seedM4HTTPRows(t, hn, &modelconfigtest.Configuration{
		ID: visitWireGroup, Name: "Visit official", State: modelrouting.RoutingActive, Backend: modelrouting.BackendCodex,
		Binding: modelrouting.Binding{
			Kind: modelrouting.BindingPlatform, CredentialID: "fixture-key",
			ModelID: visitWirePrimary, AuxiliaryModelIDs: []string{visitWireAuxiliary},
		},
	})
	if err := hn.h.Agents.Save(agentapi.Agent{
		Name: visitWireAgent, AcpBackend: modelrouting.BackendCodex, ModelBinding: modelrouting.ConfigurationReference(visitWireGroup),
	}); err != nil {
		t.Fatal(err)
	}
	var run models.Run
	if err := hn.db.First(&run, "id = ?", runID).Error; err != nil {
		t.Fatal(err)
	}
	run.Graph.FindNode(nodeID).Config = map[string]any{models.AgentProfileKey: visitWireAgent}
	run.Graph.Nodes = append(run.Graph.Nodes, models.Node{
		ID: "no-agent", Type: models.NodeTypeAgent,
		Config: map[string]any{models.AgentProfileKey: "missing-agent"},
	})
	if err := hn.db.Save(&run).Error; err != nil {
		t.Fatal(err)
	}
	var visit models.ReactConversation
	if err := hn.db.First(&visit, "run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, 1).Error; err != nil {
		t.Fatal(err)
	}
	return visit
}

func readVisitWireConversation(t *testing.T, hn *harness, id uint) models.ReactConversation {
	t.Helper()
	var row models.ReactConversation
	if err := hn.db.First(&row, id).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

type heldVisitModelProvider struct {
	fakeProvider
	started    chan runtime.NodeReq
	release    chan struct{}
	finished   chan struct{}
	alignments atomic.Int32
}

func (p *heldVisitModelProvider) AlignChatRoute(context.Context, runtime.NodeReq) (apperr.Code, bool, error) {
	p.alignments.Add(1)
	return "", false, nil
}

func (p *heldVisitModelProvider) ReactReply(
	ctx context.Context, req runtime.NodeReq, _ []models.ReactMessage, _ string, _ []models.PromptImage, _ bool,
) runtime.ReactTurn {
	p.started <- req
	defer close(p.finished)
	select {
	case <-ctx.Done():
	case <-p.release:
	}
	return runtime.ReactTurn{Msg: "completed on the original route"}
}

func captureActiveVisitModel(t *testing.T, contract *m4HTTPContract) {
	t.Helper()
	const runID, nodeID = "visit-active", "clarify"
	provider := &heldVisitModelProvider{
		started: make(chan runtime.NodeReq, 1), release: make(chan struct{}), finished: make(chan struct{}),
	}
	hn := newHarness(t, provider)
	t.Cleanup(func() {
		close(provider.release)
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		poll := time.NewTicker(time.Millisecond)
		defer poll.Stop()
		for !hn.h.Eng.ReviewSessionReady(runID, nodeID) {
			select {
			case <-poll.C:
			case <-timeout.C:
				t.Error("clarify provider did not settle before test cleanup")
				return
			}
		}
	})
	visit := seedVisitWireRun(t, hn, runID, nodeID)
	visit.CurrentModelSet, visit.AppliedModelSet = true, true
	visit.CurrentConfigurationID, visit.AppliedConfigurationID = visitWireGroup, visitWireGroup
	visit.CurrentModelID, visit.AppliedModelID = visitWireAuxiliary, visitWireAuxiliary
	visit.CurrentReasoningEffort, visit.AppliedReasoningEffort = "high", "high"
	visit.CurrentServiceTier, visit.AppliedServiceTier = "fast", "fast"
	if err := hn.db.Save(&visit).Error; err != nil {
		t.Fatal(err)
	}
	sb := models.Sandbox{
		Name: "visit-active-sandbox", Profile: visitWireAgent, Status: models.SandboxStatusRunning, Purpose: models.SandboxPurposeRun,
		RunID: runID, NodeID: nodeID, Host: "127.0.0.1", ACPPort: 34567, ModelBindingFingerprint: "original-visit-binding",
	}
	seedM4HTTPRows(t, hn, &sb)
	hn.fg.SetStatus(sb.Name, "running")
	if _, err := hn.engine().EnqueueClarifyTurnAs("", runID, nodeID, "hold this running turn", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-provider.started:
		if req.ChatRoute == nil || req.ChatRoute.ConfigurationID != visitWireGroup || req.ChatRoute.ModelID != visitWireAuxiliary {
			t.Fatalf("active turn started on the wrong route: %+v", req.ChatRoute)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clarify provider did not start")
	}
	alignmentCount := provider.alignments.Load()
	beforeQueue, ok := hn.h.Eng.ReviewSessionSnapshotFor(runID, nodeID)
	if !ok || !beforeQueue.Busy || beforeQueue.ActiveItem["id"] == nil || alignmentCount != 1 {
		t.Fatalf("expected active, once-aligned clarify turn, got %+v and %d alignments", beforeQueue, alignmentCount)
	}
	beforeVisit := readVisitWireConversation(t, hn, visit.ID)
	var beforeSandbox models.Sandbox
	if err := hn.db.First(&beforeSandbox, sb.ID).Error; err != nil {
		t.Fatal(err)
	}

	path := "/api/runs/" + runID + "/nodes/" + nodeID + "/model"
	contract.record("browser_post_while_turn_active", hn.do(http.MethodPost, path, map[string]any{
		"modelId": "", "reasoningEffort": "", "serviceTier": "",
	}), http.StatusOK)
	contract.record("browser_get_new_choice_while_turn_active", hn.do(http.MethodGet, path, nil), http.StatusOK)

	afterQueue, ok := hn.h.Eng.ReviewSessionSnapshotFor(runID, nodeID)
	if !ok || !reflect.DeepEqual(afterQueue, beforeQueue) || provider.alignments.Load() != alignmentCount {
		t.Fatalf("selection changed the live turn or aligned its route: before %+v, after %+v, alignments %d",
			beforeQueue, afterQueue, provider.alignments.Load())
	}
	select {
	case <-provider.finished:
		t.Fatal("saving a choice ended the active provider call")
	default:
	}
	beforeVisit.CurrentModelID, beforeVisit.CurrentReasoningEffort, beforeVisit.CurrentServiceTier = "", "", ""
	if got := readVisitWireConversation(t, hn, visit.ID); !reflect.DeepEqual(got, beforeVisit) {
		t.Fatalf("selection changed more than the next-turn choice: got %+v, want %+v", got, beforeVisit)
	}
	var afterSandbox models.Sandbox
	if err := hn.db.First(&afterSandbox, sb.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(afterSandbox, beforeSandbox) || !hn.fg.Has(sb.Name) {
		t.Fatalf("selection changed the running sandbox: before %+v, after %+v", beforeSandbox, afterSandbox)
	}
}
