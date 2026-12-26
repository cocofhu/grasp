package handlers_test

import (
	"net/http"
	"testing"
	"time"

	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
)

func TestReportingPricingHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	const path = "/api/stats/token/pricing"
	wire.record("anonymous", hn.doWithCookie(http.MethodGet, path, nil, ""), http.StatusUnauthorized)
	wire.request("default", http.MethodGet, path, nil, http.StatusOK)
	wire.request("member_write", http.MethodPut, path, map[string]any{"currency": "CNY"}, http.StatusForbidden)
	enableAdmin(t, hn.db)
	wire.request("malformed_payload", http.MethodPut, path, map[string]any{"models": "not a table"}, http.StatusBadRequest)
	wire.request("unknown_currency", http.MethodPut, path, map[string]any{"currency": "GBP"}, http.StatusBadRequest)
	wire.request("negative_price", http.MethodPut, path, map[string]any{
		"currency": "USD", "models": map[string]any{"sample": map[string]float64{"input": -1}},
	}, http.StatusBadRequest)
	before := time.Now()
	written := wire.request("write", http.MethodPut, path, map[string]any{
		"currency": " cny ", "models": map[string]any{
			"  priced / model  ": map[string]float64{"input": 0.125, "output": 0.25, "cacheRead": 0.05, "cacheWrite": 0.1},
			"  ":                 map[string]float64{"input": 20},
		},
	}, http.StatusOK)
	after := time.Now()
	_, saved, ok := pricingconfig.New(hn.db).Read()
	if !ok {
		t.Fatal("successful pricing update did not persist a setting")
	}
	m4HTTPRequestTime(t, written, "updatedAt", saved, before, after)
	read := wire.request("read_back", http.MethodGet, path, nil, http.StatusOK)
	m4HTTPRequestTime(t, read, "updatedAt", saved, before, after)
	wire.assertGolden("reporting_pricing_http_contract.json")
}
