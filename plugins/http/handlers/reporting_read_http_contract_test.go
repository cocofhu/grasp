package handlers_test

import (
	"net/http"
	"testing"
	"time"
)

func TestReportingReadHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	const stats = "/api/stats/token"
	const events = stats + "/events"
	const platform = "/api/stats/platform-status"
	const window = "?from=2026-01-02&to=2026-01-02&timezone=UTC"

	before := time.Now()
	status := wire.request("platform_status", http.MethodGet, platform+"?utcOffsetMinutes=480", nil, http.StatusOK).(map[string]any)
	asOf, _ := status["asOf"].(string)
	stamp, err := time.Parse(time.RFC3339Nano, asOf)
	if err != nil || stamp.Before(before) || stamp.After(time.Now()) {
		t.Fatalf("unexpected platform status timestamp %q", asOf)
	}
	status["asOf"] = "<request-time>"
	wire.request("platform_offset_invalid", http.MethodGet, platform+"?utcOffsetMinutes=invalid", nil, http.StatusBadRequest)
	wire.request("platform_timezone_invalid", http.MethodGet, platform+"?timezone=Invalid/Zone", nil, http.StatusBadRequest)
	wire.request("empty_token_stats", http.MethodGet, stats+window, nil, http.StatusOK)
	wire.request("empty_token_events", http.MethodGet, events+window+"&page=2&pageSize=10", nil, http.StatusOK)
	wire.request("stats_range_invalid", http.MethodGet, stats+"?from=invalid", nil, http.StatusBadRequest)
	wire.request("events_offset_invalid", http.MethodGet, events+"?utcOffsetMinutes=invalid", nil, http.StatusBadRequest)

	hn.h.Dash = nil
	hn.h.Reporting = nil
	wire.request("unavailable_platform", http.MethodGet, platform, nil, http.StatusInternalServerError)
	wire.request("unavailable_stats", http.MethodGet, stats, nil, http.StatusInternalServerError)
	wire.assertGolden("reporting_read_http_contract.json")
}
