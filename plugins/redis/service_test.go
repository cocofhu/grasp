package redis

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

type tenant string

func (id tenant) TenantID() string { return string(id) }

func TestOptionalNotifications(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := New(ctx, "", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := New(t.Context(), "invalid", tenant("")); err == nil {
		t.Fatal("missing tenant")
	}
	if _, err := New(t.Context(), "bad-url", tenant("test")); err == nil {
		t.Fatal("bad config")
	}
	off, err := New(t.Context(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ch, release := off.Watch("job")
	if ch != nil {
		t.Fatal("disabled reader")
	}
	release()
	off.Notify("job")
	if err := off.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

// Cut only the test client's connection. The upstream server remains
// available for concurrent tests. No shared data or keys are changed.
type relay struct {
	net.Listener
	mu      sync.Mutex
	offline bool
	clients map[net.Conn]bool
}

func (p *relay) isolate(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.offline = down
	if down {
		for conn := range p.clients {
			_ = conn.Close()
		}
	}
}

func (p *relay) forward(conn net.Conn, upstream string) {
	defer func() {
		p.mu.Lock()
		delete(p.clients, conn)
		p.mu.Unlock()
		_ = conn.Close()
	}()
	p.mu.Lock()
	offline := p.offline
	p.clients[conn] = true
	p.mu.Unlock()
	if offline {
		return
	}
	peer, err := net.DialTimeout("tcp", upstream, time.Second)
	if err != nil {
		return
	}
	defer func() { _ = peer.Close() }()
	go func() { _, _ = io.Copy(conn, peer); _ = conn.Close() }()
	_, _ = io.Copy(peer, conn)
}

func testRelay(t *testing.T) *relay {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set TEST_REDIS_ADDR for the Redis integration check")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &relay{Listener: ln, clients: map[net.Conn]bool{}}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go p.forward(conn, addr)
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); p.isolate(true) })
	return p
}

func TestRedisRecovery(t *testing.T) {
	relay := testRelay(t)
	url := "redis://" + relay.Addr().String() + "/0"
	newNode := func(id tenant) *Service {
		svc, err := New(t.Context(), url, id)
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
	tenantID := tenant(rand.Text())
	a, b, other := newNode(tenantID), newNode(tenantID), newNode(tenant(rand.Text()))
	seen, stop := b.Watch("same")
	defer stop()
	wrong, remove := other.Watch("same")
	defer remove()
	idle, end := b.Watch("other")
	defer end()
	check := func() {
		t.Helper()
		deadline := time.After(10 * time.Second)
		tick := time.NewTicker(60 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-deadline:
				t.Fatal("no notification after reconnect")
			case <-tick.C:
				a.Notify("same")
			case <-seen:
				return
			}
		}
	}
	check()
	relay.isolate(true)
	start := time.Now()
	for range 10000 {
		a.Notify("dropped")
	}
	if time.Since(start) > time.Second {
		t.Fatal("Redis failure blocked caller")
	}
	if os.Getenv("GRASP_CLUSTER_TEST") == "1" {
		store := turnqueue.NewPendingStore(databasetest.TemporarySQLite(t))
		runLoad(t, store.WithWakeups(a), store.WithWakeups(b))
	} else {
		time.Sleep(250 * time.Millisecond)
	}
	relay.isolate(false)
	check()
	select {
	case <-wrong:
		t.Fatal("cross-tenant publication")
	case <-idle:
		t.Fatal("cross-conversation publication")
	default:
	}
	stop()
	stop()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.viewers["same"]) != 0 {
		t.Fatal("subscriber leak")
	}
}

func TestPeerOnlyWakeSkipsPublisherAndKeepsQueueEcho(t *testing.T) {
	const key = "artifact:chat"
	newNode := func() (*Service, chan struct{}) {
		ch := make(chan struct{}, 2)
		return &Service{node: rand.Text(), wake: make(chan string, 2), viewers: map[string]map[chan struct{}]struct{}{key: {ch: {}}}}, ch
	}
	a, local := newNode()
	b, remote := newNode()
	a.NotifyPeers(key)
	payload := <-a.wake
	a.deliver(payload)
	b.deliver(payload)
	if len(local) != 0 || len(remote) != 1 {
		t.Fatalf("unexpected peer delivery: local=%d remote=%d", len(local), len(remote))
	}
	a.Notify(key)
	payload = <-a.wake
	a.deliver(payload)
	b.deliver(payload)
	if payload != key || len(local) != 1 || len(remote) != 2 {
		t.Fatal("ordinary queue hints must still reach all observers")
	}
}
