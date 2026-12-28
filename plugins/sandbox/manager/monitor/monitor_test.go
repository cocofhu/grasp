package monitor

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
)

func TestFencedCacheAndHistory(t *testing.T) {
	ctx := t.Context()
	server := miniredis.RunT(t)
	m := New(databasetest.TemporarySQLite(t), "tenant", "redis://"+server.Addr(), nil)
	defer func() { _ = m.cache.Close() }()
	key := m.prefix + "app"
	if err := m.cache.Set(ctx, key+":lease", "active", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	at := now.Add(-20 * time.Minute).UnixMilli()
	raw, _ := json.Marshal(link.MetricSample{At: at, Millis: 10000, Values: map[string]float64{"cpu": 34}})
	for _, step := range []struct {
		token string
		want  int
	}{{"old", -1}, {"active", 1}, {"active", 0}} {
		result, err := appendSample.Run(ctx, m.cache, []string{key + ":lease", key, key + ":seq"}, step.token, at, raw, 0).Int()
		if err != nil || result != step.want {
			t.Fatal(result, err)
		}
	}
	if err := m.flush(ctx, "app", now); err != nil {
		t.Fatal(err)
	}
	if err := m.flush(ctx, "app", now); err != nil {
		t.Fatal(err)
	}
	for _, duration := range []time.Duration{time.Hour / 2, 3 * time.Hour, 48 * time.Hour, 15 * 24 * time.Hour} {
		window, err := m.Read(ctx, "app", now.Add(-duration).UnixMilli(), now.UnixMilli())
		if err != nil || window.Summary["cpu"].Count != 1 || window.Summary["cpu"].Average != 34 {
			t.Fatal(duration, window, err)
		}
	}
}
