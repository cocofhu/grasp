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
