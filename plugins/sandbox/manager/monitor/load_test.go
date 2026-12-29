package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// BenchmarkProjectMetricsBurst simulates a synchronized reconnect. Each
// Runner sends a fresh sample plus a replay. Two readers per project request
// the current window. This measures the control plane through miniredis and
// SQLite, not guest sampling, browser rendering or production network cost.
func BenchmarkProjectMetricsBurst(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			db := databasetest.TemporarySQLite(b)
			rows := make([]sandboxschema.Sandbox, n)
			for i := range rows {
				id := fmt.Sprintf("project-%d", i)
				rows[i] = sandboxschema.Sandbox{Name: id, ProjectOwner: "user", ProjectID: id, Status: sandboxstate.SandboxStatusRunning}
			}
			if err := db.CreateInBatches(&rows, 25).Error; err != nil {
				b.Fatal(err)
			}
			endpoint := "redis://" + miniredis.RunT(b).Addr()
			var sample link.MetricSample
			m := New(db, "tenant", endpoint, func(ctx context.Context, _ string) (net.Conn, error) {
				read, write := net.Pipe()
				go func(payload link.MetricSample) {
					defer func() { _ = write.Close() }()
					enc := json.NewEncoder(write)
					_ = enc.Encode(payload)
					_ = enc.Encode(payload)
				}(sample)
				return read, nil
			})
			defer func() { _ = m.cache.Close() }()
			ctx := b.Context()
			var latencies []time.Duration
			var cycles int64
			b.ReportAllocs()
			for b.Loop() {
				cycles++
				sample = link.MetricSample{Version: 1, Boot: "0123456789abcdef0123456789abcdef", At: time.Now().UnixMilli(), Millis: 10000, Sequence: cycles, Values: map[string]float64{"cpu": 35, "memory": 20, "disk": 30, "rx": 200, "tx": 100}}
				burst := make([]time.Duration, n)
				var wg sync.WaitGroup
				for i, guest := range rows {
					wg.Go(func() {
						start := time.Now()
						m.consume(ctx, record.Resident(guest))
						for range 2 {
							window, err := m.Read(ctx, guest.ProjectID, sample.At-900000, sample.At+1)
							if err != nil || window.Summary["cpu"].Count != cycles || window.Summary["cpu"].Peak != 35 {
								b.Errorf("%s: replay or missing sample after reconnect, %v, %v", guest.ProjectID, window.Summary, err)
								return
							}
						}
						burst[i] = time.Since(start)
					})
				}
				wg.Wait()
				latencies = append(latencies, burst...)
			}
			var persisted int64
			if err := db.Model(&sandboxschema.SandboxMetricBucket{}).Count(&persisted).Error; err != nil || persisted < int64(3*n) {
				b.Fatalf("persistent history: %d buckets, %v", persisted, err)
			}
			slices.Sort(latencies)
			b.ReportMetric(float64(latencies[len(latencies)*95/100].Microseconds())/1000, "ms/p95")
			b.ReportMetric(float64(n*b.N)/b.Elapsed().Seconds(), "projects/s")
			b.ReportMetric(float64(m.cache.PoolStats().TotalConns), "redis-conns")
		})
	}
}
