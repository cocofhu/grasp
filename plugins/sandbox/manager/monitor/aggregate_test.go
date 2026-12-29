package monitor

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	api "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

func TestRollupsKeepPeak(t *testing.T) {
	samples := []api.MetricPoint{}
	for i, x := range []float64{100, 0, 20} {
		samples = append(samples, point(link.MetricSample{At: int64(i+1) * 30000, Millis: int64(i+1) * 5000, Values: map[string]float64{"cpu": x}}))
	}
	rows := buckets(buckets(samples, 60000), 300000)
	v := rows[0].Values["cpu"]
	if v.PeakAt != 30000 || v.Peak != 100 || v.Count != 3 || v.Average < 26.66 || v.Average > 26.67 {
		t.Fatal(v)
	}
	if _, ok := rows[0].Values["disk"]; ok {
		t.Fatal("missing metric became zero")
	}
	now := time.Now()
	_, step := resolution(now, now.AddDate(0, 0, -30).UnixMilli(), now.UnixMilli())
	if 30*86400000/step > 720 {
		t.Fatal(step)
	}
}

func TestLatestRollupExcludesMissingValues(t *testing.T) {
	rows := buckets([]api.MetricPoint{
		point(link.MetricSample{At: 12000, Values: map[string]float64{"disk": 88}}),
		point(link.MetricSample{At: 22000, Values: map[string]float64{"cpu": 17}}),
	}, 60000)
	summary := map[string]api.Statistic{}
	merge(summary, rows[0])
	keepLatest(summary, rows[0])
	if len(summary) != 1 || summary["cpu"].Last != 17 || rows[0].Values["disk"].Last != 88 {
		t.Fatalf("wrong current metrics or lost history: %v %v", summary, rows)
	}
	keepLatest(summary, api.MetricPoint{At: 30000})
	if len(summary) != 0 {
		t.Fatalf("empty sample retained stale values: %v", summary)
	}
}
