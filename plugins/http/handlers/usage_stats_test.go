package handlers_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestUsageStatsAcrossLocalMidnight(t *testing.T) {
	hn := newHarness(t)
	const statsPath = "/api/stats/token"
	const events = statsPath + "/events"
	const prices = statsPath + "/pricing"
	const both = "?timezone=Asia/Shanghai&granularity=day&from=2026-01-01&to=2026-01-02"
	const second = "?utcOffsetMinutes=480&from=2026-01-02&to=2026-01-02"
	midnight := time.Date(2026, 1, 1, 16, 0, 0, 0, time.UTC)
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "chat", UserID: "admin", Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "other", UserID: "someone", Status: sessionstate.Running},
	)
	writer := ledgertest.Writer(hn.db)
	for _, sample := range []struct {
		id, model string
		at        time.Time
		usage     tokens.ModelTokenUsage
	}{
		{"first", "alpha", midnight.Add(-time.Second), tokens.ModelTokenUsage{InputTokens: 1_000_000, OutputTokens: 250_000, CacheReadTokens: 125_000, CacheWriteTokens: 125_000}},
		{"boundary", "beta", midnight, tokens.ModelTokenUsage{InputTokens: 500_000, OutputTokens: 250_000}},
		{"last", "alpha", midnight.Add(time.Second), tokens.ModelTokenUsage{OutputTokens: 125_000}},
	} {
		writer.Report(t.Context(), usageinput.Report{
			ID: sample.id, At: sample.at, SessionID: "chat", Source: tokens.TokenLedgerSourceConversation, Phase: tokens.TokenLedgerPhaseChat,
			ByModel: tokens.TokenUsageByModel{sample.model: sample.usage},
		})
	}

	wire := newM4HTTPContract(t, hn)
	for _, path := range []string{statsPath, events, prices} {
		wire.record("anonymous "+path, hn.doWithCookie(http.MethodGet, path, nil, ""), http.StatusUnauthorized)
		wire.request("member "+path, http.MethodGet, path, nil, http.StatusOK)
	}
	table := map[string]any{"currency": "CNY", "models": map[string]any{
		"alpha": map[string]int{"input": 2, "output": 8, "cacheRead": 1, "cacheWrite": 3},
		"beta":  map[string]int{"input": 4, "output": 12},
	}}
	wire.record("anonymous PUT", hn.doWithCookie(http.MethodPut, prices, table, ""), http.StatusUnauthorized)
	wire.request("member PUT", http.MethodPut, prices, table, http.StatusForbidden)
	enableAdmin(t, hn.db)
	written := wire.request("admin PUT", http.MethodPut, prices, table, http.StatusOK)
	if read := wire.request("saved", http.MethodGet, prices, nil, http.StatusOK); !reflect.DeepEqual(read, written) {
		t.Fatalf("pricing read %v differs from write %v", read, written)
	}

	get := func(path string, dst any) {
		t.Helper()
		w := hn.do(http.MethodGet, path, nil)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), dst) != nil {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	var all, day, filtered stats.GlobalTokenStatsResult
	get(statsPath+both, &all)
	if all.Currency != "CNY" || all.KPI.Total != 2_375_000 || all.KPI.Cost != 10.5 || all.KPI.EventCount != 3 ||
		all.KPI.ModelCount != 2 || len(all.Trend) != 2 || all.Trend[0].Total != 1_500_000 || all.Trend[1].Total != 875_000 {
		t.Fatalf("two days: %+v, trend %+v", all.KPI, all.Trend)
	}
	var task stats.ConversationTaskInfo
	get("/api/conversations/chat/task-info", &task)
	if task.Usage.Total != all.KPI.Total || task.Usage.Cost == nil || *task.Usage.Cost != all.KPI.Cost || task.Usage.Currency != all.Currency {
		t.Fatalf("task usage: %+v", task.Usage)
	}
	wire.request("other task", http.MethodGet, "/api/conversations/other/task-info", nil, http.StatusNotFound)
	get(statsPath+second, &day)
	if day.KPI.Total != 875_000 || day.KPI.Cost != 6 || day.KPI.PrevTotal == nil || *day.KPI.PrevTotal != 1_500_000 ||
		day.KPI.PrevCost == nil || *day.KPI.PrevCost != 4.5 {
		t.Fatalf("second day: %+v", day.KPI)
	}
	get(statsPath+both+"&modelKey=alpha", &filtered)
	if filtered.KPI.Total != 1_625_000 || filtered.KPI.Cost != 5.5 || len(filtered.ModelRanking) != 1 || filtered.ModelRanking[0].ModelKey != "alpha" {
		t.Fatalf("alpha: %+v, ranking %+v", filtered.KPI, filtered.ModelRanking)
	}

	var page, byCost stats.TokenUsageEventsResult
	get(events+both+"&modelKey=alpha&page=2&pageSize=1", &page)
	if page.Total != 2 || page.Page != 2 || page.PageSize != 1 || page.Currency != "CNY" || len(page.Items) != 1 ||
		page.Items[0].ModelKey != "alpha" || !page.Items[0].Priced || page.Items[0].Cost != 4.5 || !page.Items[0].At.Equal(midnight.Add(-time.Second)) {
		t.Fatalf("second page: %+v", page)
	}
	get(events+second+"&sort=cost&pageSize=1", &byCost)
	if byCost.Total != 2 || len(byCost.Items) != 1 || byCost.Items[0].ModelKey != "beta" || !byCost.Items[0].At.Equal(midnight) ||
		byCost.Items[0].Total != 750_000 || byCost.Items[0].Cost != 5 {
		t.Fatalf("highest cost: %+v", byCost)
	}

	wire.request("replace", http.MethodPut, prices, map[string]any{"models": map[string]any{"alpha": map[string]int{"output": 16}}}, http.StatusOK)
	var repriced stats.GlobalTokenStatsResult
	get(statsPath+second, &repriced)
	if repriced.Currency != "USD" || repriced.KPI.Total != day.KPI.Total || repriced.KPI.UnpricedTotal != 750_000 || repriced.KPI.Cost != 2 {
		t.Fatalf("repriced day: %+v", repriced.KPI)
	}
}
