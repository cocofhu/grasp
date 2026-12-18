package handlers_test

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

const ledgerContractFilters = "?from=2025-01-02&to=2025-01-02&granularity=day&timezone=UTC"

var ledgerContractTime = time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)

func requireLedgerHTTPContract(t *testing.T, w *httptest.ResponseRecorder, sample string, status int, normalize func(map[string]any)) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("%s status=%d type=%q body=%s, want JSON status %d", sample, w.Code, w.Header().Get("Content-Type"), w.Body, status)
	}
	var actual map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &actual); err != nil {
		t.Fatalf("%s: %v", sample, err)
	}
	if normalize != nil {
		normalize(actual)
	}
	data, err := os.ReadFile("testdata/tokenledger_http_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]map[string]any
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	want, ok := snapshots[sample]
	if !ok || !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s: got %#v, want %#v", sample, actual, want)
	}
}

func seedLedgerHTTPSamples(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		var err error
		switch row := row.(type) {
		case *ledgertest.Event:
			err = ledgertest.CreateEvent(hn.db, row)
		case *ledgertest.Report:
			err = ledgertest.CreateReports(hn.db, []ledgertest.Report{*row})
		default:
			err = hn.db.Create(row).Error
		}
		if err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
}

func setLedgerHTTPPricing(t *testing.T, hn *harness) {
	t.Helper()
	_, err := reporting.SaveTokenPricing(hn.db, reporting.TokenPricing{
		Currency: reporting.TokenPricingCurrencyUSD,
		Models: map[string]reporting.TokenModelPrice{
			"metered-model": {Input: 2, Output: 4, CacheRead: 1, CacheWrite: 6},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}
