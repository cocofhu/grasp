package handlers_test

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/plugins/http/router"
)

func TestReportingReadHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	const stats = "/api/stats/token"
	const events = stats + "/events"
	const platform = "/api/stats/platform-status"
	const window = "?from=2026-01-02&to=2026-01-02&timezone=UTC"

	requestPlatformStatus(t, wire, platform+"?utcOffsetMinutes=480")
	wire.request("platform_offset_invalid", http.MethodGet, platform+"?utcOffsetMinutes=invalid", nil, http.StatusBadRequest)
	wire.request("platform_timezone_invalid", http.MethodGet, platform+"?timezone=Invalid/Zone", nil, http.StatusBadRequest)
	wire.request("empty_token_stats", http.MethodGet, stats+window, nil, http.StatusOK)
	wire.request("empty_token_events", http.MethodGet, events+window+"&page=2&pageSize=10", nil, http.StatusOK)
	wire.request("stats_range_invalid", http.MethodGet, stats+"?from=invalid", nil, http.StatusBadRequest)
	wire.request("events_offset_invalid", http.MethodGet, events+"?utcOffsetMinutes=invalid", nil, http.StatusBadRequest)

	hn.h.Reporting = nil
	hn.r = router.RouteInputs{}.Router(hn.h, nil)
	wire.request("unavailable_platform", http.MethodGet, platform, nil, http.StatusInternalServerError)
	wire.request("unavailable_stats", http.MethodGet, stats, nil, http.StatusInternalServerError)
	wire.assertGolden("reporting_read_http_contract.json")
}
