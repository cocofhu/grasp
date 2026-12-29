package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
	api "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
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

func TestWeeklyHistoryIncludesLastBucket(t *testing.T) {
	ctx := t.Context()
	m := New(databasetest.TemporarySQLite(t), "tenant", "redis://"+miniredis.RunT(t).Addr(), nil)
	defer func() { _ = m.cache.Close() }()
	const step, count = int64(5 * time.Minute / time.Millisecond), 7 * 24 * 12
	begin := time.Now().UnixMilli()/step*step - count*step
	for i := 0; i < count; i += 60 {
		var batch []api.MetricPoint
		for j := i; j < min(i+60, count); j++ {
			batch = append(batch, point(link.MetricSample{At: begin + int64(j)*step, Millis: 10000, Values: map[string]float64{"cpu": float64(j)}}))
		}
		if err := m.history.Save(ctx, "app", step, batch); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := m.history.Range(ctx, "app", step, begin, begin+count*step)
	if err != nil || len(rows) != count || rows[count-1].Values["cpu"].Last != count-1 {
		t.Fatal(len(rows), err)
	}
	// A custom window slightly shorter than a week also exercises the
	// SQL/Redis cutover and the server's second aggregation pass.
	window, err := m.Read(ctx, "app", begin+2*step, begin+(count-2)*step)
	if err != nil || window.Summary["cpu"].Count != count-4 || window.Summary["cpu"].Last != count-3 {
		t.Fatal(window.Summary, err)
	}
}

func TestReleaseOnlyOwnedLease(t *testing.T) {
	server := miniredis.RunT(t)
	m := New(databasetest.TemporarySQLite(t), "tenant", "redis://"+server.Addr(), nil)
	defer func() { _ = m.cache.Close() }()
	key := m.prefix + "app:lease"
	for _, handoff := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		m.open = func(context.Context, string) (net.Conn, error) {
			cancel()
			if handoff {
				if err := server.Set(key, "successor"); err != nil {
					t.Fatal(err)
				}
			}
			return nil, errors.New("disconnected")
		}
		m.consume(ctx, record.Resident{ProjectID: "app"})
		if server.Exists(key) != handoff {
			t.Fatalf("incorrect lease after handoff=%v", handoff)
		}
	}
}
