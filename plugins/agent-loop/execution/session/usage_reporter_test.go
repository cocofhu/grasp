package session

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	ledgerapi "github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

// Serve the same completion on the live socket and the observer's snapshot.
func usageBridge(t *testing.T, at time.Time) int {
	t.Helper()
	done := map[string]any{
		"type": "prompt_done", "stopReason": "end_turn", "reportedAt": at,
		"usage": map[string]tokens.TokenUsage{
			"named":   {InputTokens: 1_000_000, OutputTokens: 500_000},
			"default": {CacheReadTokens: 250_000, CacheWriteTokens: 125_000},
		},
	}
	live, _ := fakeACPServerFrames(t, done)
	t.Cleanup(live.Close)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("operation")
		if r.URL.Path != link.TurnObservePath {
			live.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		if err := conn.WriteJSON(sandboxtest.TurnSnapshot(r, []any{map[string]any{"op": "event", "turnSeq": 1, "opId": id, "data": done}})); err != nil {
			t.Error(err)
			return
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(bridge.Close)
	return bridge.Listener.Addr().(*net.TCPAddr).Port
}

type observedUsage struct {
	usageinput.Reporter
	reports []usageinput.Report
}

func (o *observedUsage) Report(ctx context.Context, report usageinput.Report) {
	o.reports = append(o.reports, report)
	o.Reporter.Report(ctx, report)
}

func TestUsageReporterAcrossLiveAndRecoveredTurns(t *testing.T) {
	at := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	s, row := readySourceAt(t, usageBridge(t, at))
	defer func() { _, _ = s.Close(context.Background(), row.ID, row.UserID) }()
	if _, err := pricing.Save(pricingconfig.New(s.db), pricing.Table{Currency: "USD", Models: map[string]pricing.ModelPrice{
		"named":         {Input: 2, Output: 10},
		"fixture-model": {CacheRead: 0.5, CacheWrite: 4},
	}}); err != nil {
		t.Fatal(err)
	}
	run := func(request string) string {
		t.Helper()
		receipt, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: request, Text: "same prompt"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "live usage", s.findQueue(row.ID).Idle)
		return receipt.UserMsgID
	}

	first := run("first")
	original := checkUsageReports(t, s, row, at, 1)
	// The peer has its own resident and reads the same operation at a later epoch.
	peer, _ := newSiblingController(t, s)
	observed := &observedUsage{Reporter: peer.usage}
	peer.usage = observed
	prep := conversationTurnPrep{row: row, sandboxID: row.SandboxID, resumeID: first, execution: peer.turnExecutionSnapshot(row, at)}
	out := peer.newChat(row.ID).runAgent(gateway.WithExecution(gateway.WithWorkerGeneration(t.Context(), s.env.SessionClient(row.ID).WorkerGeneration()), first, 2), prep, conversationops.TurnInput{})
	if client := peer.env.SessionClient(row.ID); client != nil {
		client.Close()
	}
	if out.Err != nil || out.Usage == nil || out.Usage.Total() != 1_875_000 || len(observed.reports) != 1 ||
		observed.reports[0].ID != gateway.TurnOperation(first) || observed.reports[0].Partial || !observed.reports[0].At.Equal(at) ||
		observed.reports[0].ByModel["fixture-model"].CacheWriteTokens != 125_000 {
		t.Fatalf("recovered usage = %+v, reports=%+v, %v", out.Usage, observed.reports, out.Err)
	}
	if replay := checkUsageReports(t, s, row, at, 1); !slices.Equal(replay, original) {
		t.Fatalf("replay replaced events: %+v -> %+v", original, replay)
	}
	if second := run("second"); second == first {
		t.Fatal("independent executions shared an operation")
	}
	both := checkUsageReports(t, s, row, at, 2)
	if both[0].ReportID != both[1].ReportID || both[2].ReportID != both[3].ReportID || both[0].ReportID == both[2].ReportID {
		t.Fatalf("unexpected grouping by receipt: %+v", both)
	}
}

func checkUsageReports(t *testing.T, s *Service, row *conversationapi.Session, at time.Time, turns int64) []ledgerapi.Event {
	t.Helper()
	reader := queries.ReaderFor(s.db)
	session, err := reader.SessionUsage(t.Context(), row.ID)
	if err != nil || session.Reported != turns || session.Incomplete != 0 || len(session.Buckets) != 2 {
		t.Fatalf("receipts = %+v, %v", session, err)
	}
	events, err := reader.Events(t.Context(), ledgerapi.EventFilter{}, ledgerapi.EventCursor{})
	if err != nil || len(events) != 2*int(turns) {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for _, ev := range events {
		if ev.ReportID == "" || !ev.CreatedAt.Equal(at) || ev.Source != ledgerapi.SourceConversation ||
			ev.Phase != ledgerapi.PhaseChat || ev.Status != ledgerapi.StatusOK || ev.SessionID != row.ID || ev.SandboxID != row.SandboxID {
			t.Fatalf("operation fields = %+v", ev)
		}
		switch ev.ModelKey {
		case "named":
			if tokens.ModelTokenUsageSource(ev.ModelSource) != tokens.TokenUsageSourceUpstream || ev.ModelFilled || ev.InputTokens != 1_000_000 || ev.OutputTokens != 500_000 {
				t.Fatalf("named model = %+v", ev)
			}
		case "fixture-model":
			if ev.ModelSource != ledgerapi.ModelSourceBridge || !ev.ModelFilled || ev.CacheReadTokens != 250_000 || ev.CacheWriteTokens != 125_000 {
				t.Fatalf("bridge model = %+v", ev)
			}
		default:
			t.Fatalf("unexpected model = %+v", ev)
		}
	}
	reports := stats.Service{Ledger: reader, Pricing: pricingconfig.New(s.db)}
	res, err := reports.GlobalTokenStats(t.Context(), stats.GlobalTokenStatsQuery{
		Window: stats.TokenStatsWindowAll, Timezone: "UTC", Now: at, SessionID: row.ID,
	})
	k := res.KPI
	// Per operation: 1*2 + 0.5*10 + 0.25*0.5 + 0.125*4 USD.
	if err != nil || res.Currency != "USD" || k.Cost != 7.625*float64(turns) || k.UnpricedTotal != 0 || k.Total != 1_875_000*turns ||
		k.InputTokens != 1_000_000*turns || k.OutputTokens != 500_000*turns || k.CacheReadTokens != 250_000*turns || k.CacheWriteTokens != 125_000*turns {
		t.Fatalf("totals for %d turns = %+v %s, %v", turns, k, res.Currency, err)
	}
	t.Logf("receipts=%d events=%d input=%d output=%d cacheRead=%d cacheWrite=%d total=%d cost=%.3f USD",
		session.Reported, len(events), k.InputTokens, k.OutputTokens, k.CacheReadTokens, k.CacheWriteTokens, k.Total, k.Cost)
	return events
}
