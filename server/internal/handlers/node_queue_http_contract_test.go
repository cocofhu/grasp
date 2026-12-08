package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

type queueContractProvider struct {
	laneProvider
	started chan struct{}
	release chan struct{}
	first   sync.Once
}

func (p *queueContractProvider) ReviseInPlace(ctx context.Context, _ runtime.NodeReq, _ []models.ReactMessage, _ string, _ []models.PromptImage) runtime.ReactTurn {
	p.first.Do(func() { close(p.started) })
	select {
	case <-p.release:
	case <-ctx.Done():
	}
	return runtime.ReactTurn{Msg: "reviewed"}
}

func (*queueContractProvider) SteerSessionTurn(context.Context, string, string, string, string, []models.PromptImage) (sandboxgw.SteerStatus, error) {
	return sandboxgw.SteerDelivered, nil
}

func TestNodeQueueHTTPContract(t *testing.T) {
	const runID, nodeID, gateID = "queue-contract", "design", "hg-r"
	const runPath = "/api/runs/" + runID + "/nodes/"
	const nodeQueue = runPath + nodeID + "/queue/"
	const gateQueue = runPath + gateID + "/queue/"

	provider := &queueContractProvider{started: make(chan struct{}), release: make(chan struct{})}
	hn := newHarness(t, provider)
	t.Cleanup(func() { close(provider.release) })
	seedInboxReview(t, hn, runID, nodeID, false)

	contract := newM4HTTPContract(t, hn)
	req := httptest.NewRequest(http.MethodPost, nodeQueue+"remove", strings.NewReader(`{"itemId":"missing"}`))
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	contract.record("anonymous", w, http.StatusUnauthorized)
	req = httptest.NewRequest(http.MethodPost, nodeQueue+"remove", strings.NewReader(`{"itemId":"missing"}`))
	req.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	contract.record("cross_origin", w, http.StatusForbidden)
	contract.request("node_bad_body", http.MethodPost, nodeQueue+"remove", "malformed", http.StatusBadRequest)
	contract.request("node_no_session", http.MethodPost, nodeQueue+"steer", map[string]string{"itemId": "missing"}, http.StatusBadRequest)
	contract.request("node_no_ids", http.MethodPost, nodeQueue+"reorder", map[string]any{}, http.StatusBadRequest)
	contract.request("gate_no_producer", http.MethodPost, gateQueue+"remove", map[string]string{"itemId": "missing"}, http.StatusBadRequest)

	var run models.Run
	if err := hn.db.First(&run, "id = ?", runID).Error; err != nil {
		t.Fatal(err)
	}
	run.Graph.FindNode(gateID).Config["body_template"] = "{{nodes.design.outputs.page}}"
	if err := hn.db.Save(&run).Error; err != nil {
		t.Fatal(err)
	}

	reply := func(text string) {
		t.Helper()
		w := hn.do(http.MethodPost, runPath+gateID+"/reply", map[string]string{"text": text})
		if w.Code != http.StatusOK {
			t.Fatalf("queue %q: %d %s", text, w.Code, w.Body)
		}
	}
	reply("active")
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the original review worker did not start")
	}
	for _, text := range []string{"first", "second", "third"} {
		reply(text)
	}
	state, ok := hn.h.Eng.ReviewSessionSnapshotFor(runID, nodeID)
	if !ok || len(state.Items) != 3 || !state.Busy {
		t.Fatalf("expected one active review and three waiting items: %+v", state)
	}
	itemID := func(item map[string]any, text string) string {
		t.Helper()
		id, _ := item["id"].(string)
		if id == "" || item["text"] != text {
			t.Fatalf("expected queue item %q, got %v", text, item)
		}
		return id
	}
	active := itemID(state.ActiveItem, "active")
	first := itemID(state.Items[0], "first")
	second := itemID(state.Items[1], "second")
	third := itemID(state.Items[2], "third")

	contract.request("node_reorder", http.MethodPost, nodeQueue+"reorder", map[string][]string{"itemIds": {third, second, first}}, http.StatusOK)
	contract.request("gate_reorder", http.MethodPost, gateQueue+"reorder", map[string][]string{"itemIds": {second, first, third}}, http.StatusOK)
	contract.request("node_remove", http.MethodPost, nodeQueue+"remove", map[string]string{"itemId": first}, http.StatusOK)
	contract.request("gate_remove", http.MethodPost, gateQueue+"remove", map[string]string{"itemId": second}, http.StatusOK)
	contract.request("gate_steer_waiting", http.MethodPost, gateQueue+"steer", map[string]string{"itemId": third}, http.StatusOK)
	contract.request("node_steer_active", http.MethodPost, nodeQueue+"steer", map[string]string{"itemId": active}, http.StatusOK)
	contract.request("gate_missing_item", http.MethodPost, gateQueue+"remove", map[string]string{"itemId": first}, http.StatusBadRequest)
	contract.assertGolden("node_queue_http_contract.json")
}
