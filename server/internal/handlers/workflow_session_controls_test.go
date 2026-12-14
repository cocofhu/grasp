package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

type controlSessions struct {
	api.Sessions
	worker *controlWorker
}
type controlWorker struct {
	api.Session
	cancellations chan models.WorkflowTurnScope
}

func (s controlSessions) Get(context.Context, string) (api.Session, error) { return s.worker, nil }
func (s controlSessions) ValidateInput(string, api.Turn) error             { return nil }
func (s controlSessions) CanSupplement(context.Context, string, api.TurnScope) (bool, error) {
	return true, nil
}
func (w *controlWorker) CancelTurn(ctx context.Context, _ bool) error {
	w.cancellations <- models.WorkflowTurnScopeFromContext(ctx)
	return nil
}

func TestWorkflowSessionControlsFollowCurrentVisit(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	const id = "workflow-controller"
	r := models.Run{ID: "run-controller", WorkflowID: "workflow-control", Status: models.RunStatusRunning, ExecutionVersion: models.RunExecutionSession, SessionID: id,
		SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "clarify", AgentReady: true},
		Graph: models.Graph{Nodes: []models.Node{
			{ID: "clarify", Type: models.NodeTypeAgent, Caps: &models.AgentCapabilities{Interaction: models.InteractionClarify}},
			{ID: "implement", Type: models.NodeTypeAgent, Caps: &models.AgentCapabilities{Interaction: models.InteractionAuto}},
		}}}
	seedPublishedWorkflow(t, hn, r.WorkflowID)
	seedM4HTTPRows(t, hn, &r, &models.SoloSession{ID: id, UserID: "admin", RunID: &r.ID, Status: models.SoloStatusRunning})
	visit := func(node string) {
		v := models.StateRun{RunID: r.ID, NodeID: node, NodeType: models.NodeTypeAgent, Status: models.NodeRunStatusRunning, Iteration: 1}
		seedM4HTTPRows(t, hn, &v)
		r.SessionFlow.NodeID = node
		r.SessionFlow.VisitID = v.ID
		r.SessionFlow.Turns = []models.RunSessionTurn{{Kind: models.RunSessionTurnAutomatic, TurnID: "active-" + node, RequestID: "in-" + node}}
		if err := hn.db.Select("SessionFlow").Updates(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	visit("clarify")
	calls := make(chan models.WorkflowTurnScope, 5)
	engine := hn.engine()
	engine.Sessions = controlSessions{worker: &controlWorker{cancellations: calls}}
	hn.h.WorkflowSessionLink = func(string) (models.Run, string, error) {
		curr, _, err := engine.SessionRecords.Read(t.Context(), r.ID)
		return curr, "admin", err
	}
	base := "/api/solo/sessions/" + id
	srv := httptest.NewServer(hn.r)
	defer srv.Close()
	headers := hn.wsHeader()
	headers.Set("Origin", srv.URL)
	ws, _, err := websocket.DefaultDialer.DialContext(t.Context(), wsURL(srv.URL, base+"/chat"), headers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.Close() }()
	if err := ws.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	visit("implement")
	for _, id := range []string{"", "active-implement"} {
		if err := ws.WriteJSON(map[string]string{"type": "cancel", "turnId": id}); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-calls:
			if got.StateRunID != r.SessionFlow.VisitID || got.NodeID != "implement" || got.TurnID != id {
				t.Fatalf("wrong socket target: %+v", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing socket stop")
		}
	}
	checkTargetedWorkflowStop(t, hn, base, r.SessionFlow.VisitID, calls)
	resp := hn.do(http.MethodPost, base+"/turns", map[string]any{"text": "extra requirement"})
	if resp.Code != http.StatusOK {
		t.Fatalf("automatic supplement: %d %s", resp.Code, resp.Body.String())
	}
}

func checkTargetedWorkflowStop(t *testing.T, hn *harness, base string, visit uint, calls <-chan models.WorkflowTurnScope) {
	t.Helper()
	for _, tc := range []struct {
		target string
		visit  uint
		ok     bool
	}{{"active-clarify", visit, false}, {"active-implement", visit + 1, false}, {"active-implement", visit, true}} {
		req := httptest.NewRequest(http.MethodPost, base+"/turns/cancel", nil)
		req.Header = hn.wsHeader()
		req.Header.Set("X-Workflow-Turn", tc.target)
		req.Header.Set("X-Workflow-Visit", strconv.FormatUint(uint64(tc.visit), 10))
		resp := httptest.NewRecorder()
		hn.r.ServeHTTP(resp, req)
		want := http.StatusConflict
		if tc.ok {
			want = http.StatusOK
		}
		if resp.Code != want || (len(calls) == 1) != tc.ok {
			t.Fatalf("target %+v: HTTP %d calls=%d", tc, resp.Code, len(calls))
		}
		if tc.ok {
			if got := <-calls; got.TurnID != tc.target || got.StateRunID != visit {
				t.Fatalf("target: %+v", got)
			}
		}
	}
}
