package e2b

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"
)

func TestTwoReplicasShareProviderJournal(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("set TEST_REDIS_URL for multi-replica lifecycle tests")
	}
	provider := newLifecycleProvider(t)
	opts := lifecycleOptions(t, provider)
	ctx := t.Context()
	open := func() *Shared {
		coord, err := cluster.Open(opts.Cluster.DB, t.Name(), url, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(coord.Close)
		o := opts
		o.Cluster = coord
		o.RenewInterval = time.Second
		s, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	a, b := open(), open()
	spec := lifecycleSpec("two-replicas")
	id := spec.ID
	if a.Name() != "e2b" {
		t.Fatal(a.Name())
	}
	if _, err := a.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Create(ctx, spec); err == nil {
		t.Fatal("duplicate create")
	}
	if h, err := b.Get(ctx, id); err != nil || h.Status != driver.StatusRunning {
		t.Fatal("read from peer", err)
	}
	if rows, err := b.List(ctx); err != nil || len(rows) != 1 {
		t.Fatal("shared inventory", err)
	}
	if _, err := b.Logs(ctx, id, 10); err != nil {
		t.Fatal("logs", err)
	}
	if err := b.Stop(ctx, id); err != nil {
		t.Fatal("stop", err)
	}
	if err := a.Start(ctx, id); err != nil {
		t.Fatal("resume", err)
	}
	if err := b.Reinstall(ctx, spec, true); err == nil {
		t.Fatal("invalid retained reinstall accepted")
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		provider.mu.Lock()
		n := provider.renewed
		provider.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("remaining gateway did not renew lease")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := b.Destroy(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st, err := b.Status(ctx, id); err != nil || st != driver.StatusNotFound {
		t.Fatal("destroy", err)
	}
	if _, err := b.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing record", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.List(cancelled); err == nil {
		t.Fatal("cancelled list succeeded")
	}
	if _, err := b.Get(cancelled, id); err == nil {
		t.Fatal("cancelled lease acquired")
	}
	if _, err := b.opts.Cluster.Write(ctx, "e2b/"+id, "", "invalid journal"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.List(ctx); err == nil {
		t.Fatal("malformed journal accepted")
	}
}
