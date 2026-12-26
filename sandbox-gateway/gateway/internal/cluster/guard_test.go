package cluster

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
)

func testCluster(t *testing.T) *Cluster {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	cfg, _ := dbtest.Postgres(t)
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPlain(t.Context(), pg); err != nil {
		t.Fatal(err)
	}
	c, err := Open(pg, owner, url, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if err := CheckPlain(t.Context(), pg); err == nil {
		t.Fatal("empty encrypted installation accepted plaintext")
	}
	return c
}

func TestPeriodicOnlyClaimsIntervalAfterLock(t *testing.T) {
	c := testCluster(t)
	ctx := t.Context()
	calls := 0
	scan := func(context.Context) { calls++ }
	g, err := c.Lock(ctx, "reconcile")
	if err != nil {
		t.Fatal(err)
	}
	c.Periodic(ctx, "reconcile", time.Minute, scan)
	g.Release()
	if calls != 0 {
		t.Fatal("overlapping scan")
	}
	c.Periodic(ctx, "reconcile", time.Minute, scan)
	c.Periodic(ctx, "reconcile", time.Minute, scan)
	if calls != 1 {
		t.Fatalf("scans: %d", calls)
	}
	var local *Cluster
	local.Periodic(ctx, "reconcile", time.Minute, scan)
	if calls != 2 {
		t.Fatal("missing local scan")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	c.Periodic(cancelled, "reconcile", time.Minute, scan)
	if calls != 2 {
		t.Fatal("cancelled scan")
	}
}

func TestLockCapacityLeavesRoomForJournalAndProvider(t *testing.T) {
	c := testCluster(t)
	ctx := t.Context()
	for i := range cap(c.lifecycles) {
		g, err := c.Lock(ctx, "lifecycle/"+strconv.Itoa(i))
		if err != nil || g == nil {
			t.Fatalf("lifecycle guard %d: %v", i, err)
		}
		defer g.Release()
	}
	for i := range cap(c.probes) {
		probe, err := c.TryLock(ctx, "lifecycle/interrupted-"+strconv.Itoa(i))
		if err != nil || probe == nil {
			t.Fatal("recovery starved by foreground operations", err)
		}
		defer probe.Release()
	}
	if g, err := c.TryLock(ctx, "lifecycle/overflow"); err != nil || g != nil {
		t.Fatal("lock budget exhausted", err)
	}
	g, err := c.TryLock(ctx, "provider/0")
	if err != nil || g == nil {
		t.Fatal("nested lock starved", err)
	}
	defer g.Release()
	if same, err := c.TryRenewal(ctx, "0"); err != nil || same != nil {
		t.Fatal("renewal bypassed the same guest's provider lock", err)
	}
	for i := range cap(c.renewals) {
		g, err := c.TryRenewal(ctx, "renew-"+strconv.Itoa(i))
		if err != nil || g == nil {
			t.Fatal("renewal capacity", err)
		}
		defer g.Release()
	}
	if _, err := c.Write(ctx, "test", "", "ok"); err != nil {
		t.Fatal(err)
	}
	if limit := c.DB.Stats().MaxOpenConnections; limit <= cap(c.lifecycles)+cap(c.providers)+cap(c.renewals)+cap(c.sweeps)+cap(c.probes) {
		t.Fatal("no reserved connections")
	}
}

func TestHeartbeatRecoversMissingKeyAndIsolatesLostTransaction(t *testing.T) {
	c := testCluster(t)
	ctx := t.Context()
	// Only this private test pool's next transaction expires before its heartbeat.
	c.DB.SetMaxIdleConns(1)
	if _, err := c.DB.ExecContext(ctx, "SET idle_in_transaction_session_timeout='2s'"); err != nil {
		t.Fatal(err)
	}
	lost, err := c.Lock(ctx, "expired")
	if err != nil {
		t.Fatal(err)
	}
	defer lost.Release()
	req, cancel := context.WithCancel(ctx)
	defer cancel()
	live, err := c.Lock(req, "healthy")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Release()
	cancel()
	if live.Context.Err() == nil || live.Lifetime.Err() != nil {
		t.Fatal("client cancellation interrupted async ownership")
	}
	key := c.prefix + "lock:healthy"
	token, err := c.cache.Get(ctx, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.cache.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if other, err := c.TryLock(ctx, "healthy"); err != nil || other != nil {
		t.Fatal("Redis key loss allowed concurrent access", err)
	}
	select {
	case <-lost.Lifetime.Done():
	case <-time.After(14 * time.Second):
		t.Fatal("lost PostgreSQL connection did not cancel guarded work")
	}
	if lost.Context.Err() == nil {
		t.Fatal("request continued after lock loss")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		v, err := c.cache.Get(ctx, key).Result()
		if err == nil && v == token {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing Redis key was not renewed", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if live.Lifetime.Err() != nil {
		t.Fatal("lock loss cancelled an unrelated sandbox")
	}
	// A peer token must never be replaced by a renewal or removed by release.
	if err := c.cache.Set(ctx, key, "peer", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !c.heartbeat(ctx, tx, key, token) {
		t.Fatal("Redis contention dropped a healthy PostgreSQL lock")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	live.Release()
	if v, err := c.cache.Get(ctx, key).Result(); err != nil || v != "peer" {
		t.Fatal("peer token replaced", err)
	}
}

func TestIndependentSweepPositions(t *testing.T) {
	c := testCluster(t)
	ctx := t.Context()
	ids := []string{"z", "m", "a"}
	for i, want := range []int{0, 1, 2, 0} {
		got := c.SweepStart(ctx, "observe", ids)
		if got != want {
			t.Fatalf("pass %d starts at %d", i, got)
		}
		c.FinishSweep(ctx, "observe", ids[got])
	}
	if c.SweepStart(ctx, "delete", ids) != 0 || c.SweepStart(ctx, "observe", nil) != 0 {
		t.Fatal("delete and recovery positions must be independent")
	}
	c.FinishSweep(ctx, "observe", "m")
	if c.SweepStart(ctx, "observe", []string{"z", "t", "q", "a"}) != 3 {
		t.Fatal("lost position after deletion")
	}
}
