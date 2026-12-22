package redis

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const (
	streams = 8
	samples = 24
)

type measurements struct {
	delay        []time.Duration
	reads, hints int
	err          error
}

func (m *measurements) report(t *testing.T) {
	t.Helper()
	if m.err != nil || len(m.delay) != streams*samples {
		t.Fatalf("received %d frames: %v", len(m.delay), m.err)
	}
	slices.Sort(m.delay)
	percentile := func(n int) int64 { return m.delay[(len(m.delay)*n+99)/100-1].Milliseconds() }
	t.Logf("streams=%d frames=%d p95_ms=%d p99_ms=%d journal_reads=%d hints=%d", streams, len(m.delay), percentile(95), percentile(99), m.reads, m.hints)
}

func readStream(ctx context.Context, peer *turnqueue.PendingStore, key string, ready chan struct{}) measurements {
	m := measurements{}
	s := turnqueue.NewStream(samples)
	s.Bind(peer, key)
	events, release := s.Subscribe(func() (map[string]any, bool) { return nil, true }, -1)
	defer release()
	<-events // Initial snapshot.
	close(ready)
	for hinted := range peer.Poll(ctx, key) {
		if hinted {
			m.hints++
		}
		m.reads++
		if err := s.CatchUp(ctx); err != nil {
			m.err = err
			return m
		}
		for len(events) > 0 {
			ev := <-events
			stamp, err := strconv.ParseInt(string(ev.Data), 10, 64)
			if err != nil || ev.Seq != len(m.delay) {
				m.err = fmt.Errorf("invalid frame %d at offset %d (decode error %v)", ev.Seq, len(m.delay), err)
				return m
			}
			m.delay = append(m.delay, time.Since(time.Unix(0, stamp)))
		}
		if len(m.delay) == samples {
			return m
		}
	}
	m.err = ctx.Err()
	return m
}

func sendStream(ctx context.Context, a, b *turnqueue.PendingStore) measurements {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key, claim := rand.Text(), rand.Text()
	store := a.Fenced()
	head := turnqueue.PendingTurn{ID: claim, Started: true, Payload: fmt.Appendf(nil, `{"ID":%q,"Claim":%q}`, claim, claim)}
	if err := store.Save(key, []turnqueue.PendingTurn{head}); err != nil {
		return measurements{err: err}
	}
	s := turnqueue.NewStream(samples)
	s.Bind(store, key)
	ready := make(chan struct{})
	done := make(chan measurements, 1)
	go func() { done <- readStream(ctx, b, key, ready) }()
	<-ready
	ticker := time.NewTicker(70 * time.Millisecond)
	defer ticker.Stop()
	for range samples {
		<-ticker.C
		s.Acp(strconv.AppendInt(nil, time.Now().UnixNano(), 10))
	}
	m := <-done
	if err := store.Save(key, nil); err != nil {
		m.err = err
	}
	return m
}

func runLoad(t *testing.T, writer, reader *turnqueue.PendingStore) measurements {
	t.Helper()
	all := make(chan measurements, streams)
	for range streams {
		go func() { all <- sendStream(t.Context(), writer, reader) }()
	}
	var result measurements
	for range streams {
		m := <-all
		result.delay = append(result.delay, m.delay...)
		result.reads += m.reads
		result.hints += m.hints
		if m.err != nil {
			result.err = m.err
		}
	}
	result.report(t)
	return result
}

func loadServices(t *testing.T, driver config.DatabaseDriver, dsn string) (*turnqueue.PendingStore, *turnqueue.PendingStore) {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: driver, DSN: dsn}
	root := t.TempDir()
	open := func() *gorm.DB {
		db, err := databasetest.OpenWithFiles(cfg, root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		return db
	}
	return turnqueue.NewPendingStore(open()), turnqueue.NewPendingStore(open())
}

func notificationNode(t *testing.T, addr string, id tenant) *Service {
	t.Helper()
	svc, err := New(t.Context(), &config.Config{RedisURL: "redis://" + addr + "/0"}, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return svc
}

func TestPeerNotificationLoad(t *testing.T) {
	if os.Getenv("GRASP_CLUSTER_TEST") != "1" {
		t.Skip("run scripts/check-cluster.py for notification comparison")
	}
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverPostgres: databasetest.PostgresDSN, config.DatabaseDriverMySQL: databasetest.MySQLDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			t.Parallel()
			writer, reader := loadServices(t, driver, dsn(t))
			id := tenant(rand.Text())
			a := notificationNode(t, os.Getenv("TEST_REDIS_ADDR"), id)
			b := notificationNode(t, os.Getenv("TEST_REDIS_ADDR"), id)
			t.Run("poll", func(t *testing.T) { runLoad(t, writer, reader) })
			t.Run("redis", func(t *testing.T) {
				m := runLoad(t, writer.WithWakeups(a), reader.WithWakeups(b))
				if m.hints == 0 {
					t.Fatal("notification path was not exercised")
				}
			})
		})
	}
}

// The drill owns a throwaway Redis process. Never stop or clear the instance
// provided by a caller or CI service.
func TestRedisEmptyRestart(t *testing.T) {
	if os.Getenv("GRASP_CLUSTER_TEST") != "1" {
		t.Skip("run scripts/check-cluster.py for Redis restart")
	}
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := docker("run", "-d", "-p", "127.0.0.1::6379", "redis:7-alpine", "sh", "-c", `while true; do redis-server --save "" --appendonly no; done`)
	defer func() { _ = exec.Command("docker", "rm", "-f", id).Run() }()
	addr := docker("port", id, "6379/tcp")
	writer, reader := loadServices(t, config.DatabaseDriverPostgres, databasetest.PostgresDSN(t))
	name := tenant(rand.Text())
	a, b := notificationNode(t, addr, name), notificationNode(t, addr, name)
	writer, reader = writer.WithWakeups(a), reader.WithWakeups(b)
	if m := runLoad(t, writer, reader); m.hints == 0 {
		t.Fatal("no Redis hints before interruption")
	}
	if docker("exec", id, "redis-cli", "FLUSHDB") != "OK" {
		t.Fatal("failed to clear isolated cache")
	}
	before := docker("exec", id, "redis-cli", "INFO", "server")
	docker("exec", id, "redis-cli", "SHUTDOWN", "NOSAVE")
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := exec.CommandContext(t.Context(), "docker", "exec", id, "redis-cli", "INFO", "server").Output()
		if err == nil && runID(string(info)) != "" && runID(string(info)) != runID(before) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Redis did not restart")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if m := runLoad(t, writer, reader); m.hints == 0 {
		t.Fatal("did not resume notifications after empty restart")
	}
}

func runID(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if strings.HasPrefix(line, "run_id:") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}
