package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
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

func TestLatestSampleDoesNotInheritDisk(t *testing.T) {
	ctx := t.Context()
	m := New(databasetest.TemporarySQLite(t), "tenant", "redis://"+miniredis.RunT(t).Addr(), nil)
	defer func() { _ = m.cache.Close() }()
	key := m.prefix + "app"
	if err := m.cache.Set(ctx, key+":lease", "active", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	// Both boots are in the same ten-second bucket. An aggregated point
	// still has disk history even when the replacement cannot report it.
	end := time.Now().UnixMilli() / 10000 * 10000
	put := func(at int64, boot string, seq int64, values map[string]float64) {
		t.Helper()
		sample := link.MetricSample{Version: 1, Boot: boot, Sequence: seq, At: at, Millis: 5000, Values: values}
		raw, err := json.Marshal(sample)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := appendSample.Run(ctx, m.cache, []string{key + ":lease", key, key + ":" + boot + ":" + strconv.FormatInt(seq, 10)}, "active", at, raw, 0).Int(); err != nil || n != 1 {
			t.Fatalf("append sample: %d, %v", n, err)
		}
	}
	first, next := strings.Repeat("a", 32), strings.Repeat("b", 32)
	put(end-9000, first, 1, map[string]float64{"cpu": 12, "disk": 88, "diskBytes": 88, "diskLimit": 100})
	put(end-4000, next, 1, map[string]float64{"cpu": 17})
	for _, span := range []time.Duration{15 * time.Minute, 6 * time.Hour} {
		view, err := m.Read(ctx, "app", end-span.Milliseconds(), end)
		if err != nil {
			t.Fatal(err)
		}
		if len(view.Points) != 1 || view.Points[0].Values["disk"].Peak != 88 || view.Summary["cpu"].Last != 17 {
			t.Fatalf("lost history or current CPU: %+v", view)
		}
		for _, k := range []string{"disk", "diskBytes", "diskLimit"} {
			if _, ok := view.Summary[k]; ok {
				t.Errorf("%s: previous boot leaked %s into the current summary", span, k)
			}
		}
	}
	put(end+1000, next, 2, map[string]float64{"cpu": 20, "disk": 0, "diskBytes": 0, "diskLimit": 64})
	view, err := m.Read(ctx, "app", end-900000, end+2000)
	if err != nil {
		t.Fatal(err)
	}
	disk, ok := view.Summary["disk"]
	if !ok || disk.Last != 0 || disk.Peak != 88 || disk.Average != 44 {
		t.Errorf("missing zero or lost historical peak: %+v", disk)
	}
}
