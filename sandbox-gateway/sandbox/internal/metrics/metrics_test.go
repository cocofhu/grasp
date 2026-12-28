package metrics

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestRatesAndReset(t *testing.T) {
	a := counters{at: time.Now(), cpu: 20, rx: 100, tx: 200}
	b := counters{at: a.at.Add(10 * time.Second), cpu: 32, rx: 200, tx: 500}
	m := measure(a, b, 4)
	if m["cpu"] != 30 || m["cores"] != 1.2 || m["rx"] != 10 || m["tx"] != 30 {
		t.Fatal(m)
	}
	if _, ok := measure(a, b, -1)["cpu"]; ok {
		t.Fatal("unknown quota")
	}
	if len(measure(counters{}, a, 4)) != 0 {
		t.Fatal("first sample should have no rate")
	}
	b.cpu = 0
	if _, ok := measure(a, b, 4)["cpu"]; ok {
		t.Fatal("reset")
	}
}
func TestSubscriptionsShareSample(t *testing.T) {
	s := New(t.Context())
	var boot string
	for range 2 {
		r, w := net.Pipe()
		defer r.Close()
		defer w.Close()
		go s.Stream(t.Context(), w)
		var sample link.MetricSample
		_ = r.SetReadDeadline(time.Now().Add(time.Second))
		if err := json.NewDecoder(r).Decode(&sample); err != nil || sample.Sequence != 1 || sample.Boot == "" || boot != "" && sample.Boot != boot {
			t.Fatal(sample, err)
		}
		boot = sample.Boot
	}
}
