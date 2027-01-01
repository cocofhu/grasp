package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	conversationplugin "github.com/cocofhu/grasp/plugins/conversation"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	httpplugin "github.com/cocofhu/grasp/plugins/http"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage"
	ledgerapi "github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

type failingReport struct {
	stats.Ledger
	calls int
	err   error
}

func (r *failingReport) ScanEvents(context.Context, ledgerapi.EventFilter, func([]ledgerapi.Event)) error {
	r.calls++
	return r.err
}

func startStatusAPI(t *testing.T, reports stats.Ledger) *harness {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	host := registry.NewHost()
	services, err := registry.Register(host, "conversation", conversationplugin.Inputs{
		Context: t.Context(), MaxConcurrentTurns: func() int { return 1 }, Storage: &storage.Service{DB: db},
	}, conversationplugin.Register)
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "admin", "fixture-password", false)
	server, err := registry.Register(host, "http", httpplugin.Inputs{
		Auth: identity.NewAuth(db, func() *config.Config { return &config.Config{} }).Ports,
	}, httpplugin.Register)
	if err != nil {
		t.Fatal(err)
	}
	server.Routes.Conversation.PlatformStatus = services.PlatformStatus
	server.Routes.Usage.Ledger = reports
	server.Routes.Usage.Pricing = pricingconfig.New(db)
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	hn := &harness{r: server.Routes.Router(server.Handlers, nil), db: db}
	hn.cookie = hn.login(t)
	return hn
}

func requestPlatformStatus(t *testing.T, wire *m4HTTPContract, path string) map[string]any {
	t.Helper()
	before := time.Now()
	status := wire.request("platform_status", http.MethodGet, path, nil, http.StatusOK).(map[string]any)
	asOf, _ := status["asOf"].(string)
	stamp, err := time.Parse(time.RFC3339Nano, asOf)
	if err != nil || stamp.Before(before) || stamp.After(time.Now()) {
		t.Fatalf("unexpected platform status timestamp %q", asOf)
	}
	status["asOf"] = "<request-time>"
	return status
}

func TestPlatformStatusIndependentOfReporting(t *testing.T) {
	const path = "/api/stats/platform-status?timezone=UTC&utcOffsetMinutes=480"
	for _, tc := range []struct {
		name    string
		reports stats.Ledger
		code    string
	}{
		{"missing", nil, "installation_unavailable"},
		{"failing", &failingReport{err: errors.New("report failed")}, "request_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hn := startStatusAPI(t, tc.reports)
			seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: "chat", Status: sessionstate.Starting})
			ledgertest.Writer(hn.db).Report(t.Context(), usageinput.Report{
				ID: "turn", SessionID: "chat", At: time.Now().UTC().Add(-48 * time.Hour), Source: tokens.TokenLedgerSourceConversation,
				Usage: &tokens.TokenUsage{InputTokens: 17}, Partial: true,
			})
			wire := newM4HTTPContract(t, hn)
			failure := wire.request("report", http.MethodGet, "/api/stats/token", nil, http.StatusInternalServerError).(map[string]any)
			if failure["code"] != tc.code {
				t.Fatalf("unexpected report error: %v", failure)
			}
			wire.record("anonymous", hn.doWithCookie(http.MethodGet, path, nil, ""), http.StatusUnauthorized)
			body := requestPlatformStatus(t, wire, path)
			want := map[string]any{
				"asOf": "<request-time>", "timezone": "UTC", "runningCount": json.Number("1"),
				"cumulativeTokens": json.Number("17"), "todayTokens": json.Number("0"),
				"accounting": map[string]any{"incomplete": true, "incompleteTurns": json.Number("1"), "pendingReports": json.Number("0")},
			}
			if !reflect.DeepEqual(body, want) {
				t.Fatalf("platform status = %v, want %v", body, want)
			}
			if report, ok := tc.reports.(*failingReport); ok && report.calls != 1 {
				t.Fatalf("report calls = %d, want only the explicit token request", report.calls)
			}
		})
	}
}

func TestUsageStatsTimeout(t *testing.T) {
	hn := startStatusAPI(t, &failingReport{err: context.DeadlineExceeded})
	wire := newM4HTTPContract(t, hn)
	for _, path := range []string{"/api/stats/token", "/api/stats/token/events"} {
		failure := wire.request(path, http.MethodGet, path, nil, http.StatusServiceUnavailable).(map[string]any)
		if failure["code"] != "token_stats_timeout" || failure["id"] != "Conversation.TokenStatsTimeout" || failure["retryable"] != true {
			t.Fatalf("unexpected timeout for %s: %v", path, failure)
		}
	}
}
