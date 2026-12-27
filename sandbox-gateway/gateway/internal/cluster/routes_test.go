package cluster

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func testRoutes(t *testing.T, installation string) *Routes {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	r, err := OpenRoutes(t.Context(), installation, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func claimRunner(t *testing.T, r *Routes, pool, launch string) *RunnerLease {
	t.Helper()
	l, err := r.Claim(t.Context(), pool, "unit-7", launch)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Compare the absolute deadline as well as the complete record. A stale
// PEXPIRE is invisible to a test that checks only the holder.
func runnerDeadline(t *testing.T, l *RunnerLease) int64 {
	t.Helper()
	if !l.Current(t.Context()) {
		t.Fatal("missing current route")
	}
	end, err := l.routes.cache.Do(t.Context(), "PEXPIRETIME", l.routes.key(l.record.Pool, l.record.Instance)).Int64()
	if err != nil || end <= 0 {
		t.Fatal("route without expiry", err)
	}
	return end
}

func checkLateRunner(t *testing.T, old, current *RunnerLease) {
	t.Helper()
	deadline := runnerDeadline(t, current)
	time.Sleep(20 * time.Millisecond)
	for _, act := range []func(context.Context) (bool, error){old.Renew, old.Release, old.Release} {
		if ok, err := act(t.Context()); err != nil || ok || runnerDeadline(t, current) != deadline {
			t.Fatal("stale action changed successor or deadline", err)
		}
	}
}

func TestRunnerOwnership(t *testing.T) {
	id := rand.Text()
	a, b := testRoutes(t, id), testRoutes(t, id)
	ctx := t.Context()
	old := claimRunner(t, a, "p", "i1")
	q := claimRunner(t, a, "q", "j1")
	other := runnerDeadline(t, q)
	same := claimRunner(t, a, "p", "i1")
	if old.record.Connection == same.record.Connection || old.Current(ctx) {
		t.Fatal("reconnect reused generation")
	}
	checkLateRunner(t, old, same)
	next := claimRunner(t, b, "p", "i1")
	if next.record.Owner == same.record.Owner || next.record.Connection == same.record.Connection {
		t.Fatal("missing distinct owner or connection")
	}
	checkLateRunner(t, same, next)
	wrong := *next
	wrong.record.Owner = a.owner
	checkLateRunner(t, &wrong, next)
	before := runnerDeadline(t, next)
	if ok, err := next.Renew(ctx); err != nil || !ok || runnerDeadline(t, next) <= before {
		t.Fatal("current renewal failed", err)
	}
	restart := claimRunner(t, b, "p", "i2")
	checkLateRunner(t, next, restart)
	if ok, err := restart.Release(ctx); err != nil || !ok || restart.Current(ctx) {
		t.Fatal("current release failed", err)
	}
	if ok, err := restart.Release(ctx); err != nil || ok || runnerDeadline(t, q) != other {
		t.Fatal("repeat release or pool isolation", err)
	}
	body, err := a.cache.Get(ctx, a.key("q", "unit-7")).Bytes()
	var got map[string]string
	if err != nil || json.Unmarshal(body, &got) != nil || len(got) != 5 || got["pool"] != "q" || got["instance"] != "unit-7" || got["binding"] != "j1" || got["owner"] != a.owner || got["connection"] != q.record.Connection {
		t.Fatal("unexpected route fields", err)
	}
	if _, err = q.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerLeaseExpires(t *testing.T) {
	id := rand.Text()
	a, b := testRoutes(t, id), testRoutes(t, id)
	ctx := t.Context()
	b.ttl = time.Second
	old := claimRunner(t, a, "p", "launch")
	active := claimRunner(t, b, "p", "launch")
	q := claimRunner(t, a, "q", "other")
	checkLateRunner(t, old, active)
	remaining, err := b.cache.PTTL(ctx, b.key("p", "unit-7")).Result()
	if err != nil || remaining <= 0 || remaining > b.ttl {
		t.Fatal("no live lease", err)
	}
	time.Sleep(remaining + 50*time.Millisecond)
	if err := a.cache.Get(ctx, a.key("p", "unit-7")).Err(); err != redis.Nil || !q.Current(ctx) {
		t.Fatal("expiry or pool isolation", err)
	}
	for _, stale := range []*RunnerLease{old, active} {
		if ok, err := stale.Renew(ctx); ok || err != nil {
			t.Fatal("revived expired lease", err)
		}
	}
	fresh := claimRunner(t, b, "p", "launch")
	checkLateRunner(t, active, fresh)
	if _, err = q.Release(ctx); err != nil || !fresh.Current(ctx) {
		t.Fatal("cross-pool release", err)
	}
	if _, err = fresh.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerRouteUnavailable(t *testing.T) {
	ctx := t.Context()
	if r, err := OpenRoutes(ctx, "installation", "invalid"); err == nil {
		r.Close()
		t.Fatal("accepted invalid redis URL")
	}
	r := testRoutes(t, rand.Text())
	l := claimRunner(t, r, "p", "launch")
	r.Close()
	if l.Current(ctx) || r.Ready(ctx) == nil {
		t.Fatal("offline Redis reported ready")
	}
	if _, err := r.Claim(ctx, "p", "unit-7", "launch"); err == nil {
		t.Fatal("registered without Redis")
	}
	if ok, err := l.Renew(ctx); err == nil || ok {
		t.Fatal("renewed without Redis")
	}
	if ok, err := l.Release(ctx); err == nil || ok {
		t.Fatal("released without Redis")
	}
}

func TestRunnerHeartbeatStopsOnTakeover(t *testing.T) {
	r := testRoutes(t, rand.Text())
	r.ttl = 1500 * time.Millisecond
	l := claimRunner(t, r, "p", "launch")
	first := runnerDeadline(t, l)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); l.Maintain(ctx, nil) }()
	deadline := time.Now().Add(3 * time.Second)
	for runnerDeadline(t, l) == first {
		if time.Now().After(deadline) {
			t.Fatal("route was never renewed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	next := claimRunner(t, r, "p", "launch")
	end := runnerDeadline(t, next)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stale heartbeat did not stop")
	}
	if end != runnerDeadline(t, next) {
		t.Fatal("heartbeat changed replacement deadline")
	}
	if _, err := next.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerRequiresCompleteRoute(t *testing.T) {
	ctx := t.Context()
	var missing *Routes
	if missing.Ready(ctx) == nil {
		t.Fatal("missing route store ready")
	}
	r := testRoutes(t, rand.Text())
	for _, args := range [][3]string{{"", "instance", "launch"}, {"p", "", "launch"}, {"p", "instance", ""}} {
		if _, err := r.Claim(ctx, args[0], args[1], args[2]); err == nil {
			t.Fatal("accepted incomplete route")
		}
	}
	expired, cancel := context.WithCancel(ctx)
	cancel()
	if other, err := OpenRoutes(expired, rand.Text(), os.Getenv("TEST_REDIS_URL")); err == nil {
		other.Close()
		t.Fatal("canceled Redis startup succeeded")
	}
	l := claimRunner(t, r, "p", "launch")
	l.Maintain(expired, nil)
	if ok, err := l.Release(ctx); !ok || err != nil {
		t.Fatal("release after cancellation", err)
	}
}
