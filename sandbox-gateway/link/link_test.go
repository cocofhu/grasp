package link

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHeartbeatLeavesTimeToRefreshWriteDeadline(t *testing.T) {
	cfg := config()
	if !cfg.EnableKeepAlive || cfg.KeepAliveInterval <= 0 || cfg.KeepAliveInterval >= cfg.ConnectionWriteTimeout/2 {
		t.Fatalf("idle heartbeat %v must run before half of write timeout %v", cfg.KeepAliveInterval, cfg.ConnectionWriteTimeout)
	}
}

func TestRegistrationIdentity(t *testing.T) {
	a := Agent{Pool: "demo", Generation: "new", Key: strings.Repeat("x", 32)}
	if err := a.Run(t.Context(), "wss://example.org/runner", nil, nil); err == nil {
		t.Fatal("missing Runner instance")
	}
	a.Instance = "i"
	for _, bad := range []string{"", "http://example.net", "https://server/a", "wss://user@server/runner", "wss://s/runner?q", "wss://s/runner#f", "http://localhost", "ws://127.0.0.1/runner", "wss://", "wss://a,b/runner", "wss://a/runner,wss://b/runner", "wss://a:0/runner", "wss://a:65536/runner", "wss://a/_grasp/runtime"} {
		if err := a.Run(t.Context(), bad, nil, nil); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, good := range []string{"wss://example.org/runner", "wss://[::1]:1234/runner"} {
		if ValidateGateway(good) != nil {
			t.Fatal(good)
		}
	}
	a.Key = ""
	if err := a.Run(t.Context(), "wss://example.org/runner", nil, nil); err == nil {
		t.Fatal("missing key")
	}
}

func testCA(s *httptest.Server) string {
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}))
}
func echo(ctx context.Context, l net.Listener) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		wg.Go(func() { defer c.Close(); _, _ = io.Copy(c, c) })
	}
}

func tryRoundTrip(ctx context.Context, r *Registry, key string) error {
	c, err := r.open(ctx, key, r.Generation(ctx, key))
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = io.WriteString(c, "test"); err != nil {
		return err
	}
	data := make([]byte, 4)
	if _, err = io.ReadFull(c, data); err != nil {
		return err
	}
	if string(data) != "test" {
		return fmt.Errorf("bad response %q", data)
	}
	return nil
}

func until(t *testing.T, f func() bool) {
	t.Helper()
	end := time.After(6 * time.Second)
	for !f() {
		select {
		case <-end:
			t.Fatal("connection state did not converge")
		case <-time.After(time.Millisecond * 5):
		}
	}
}

func servePeer(r *Registry, w http.ResponseWriter, req *http.Request, key string, current func(context.Context) bool) {
	c := Accept(w, req)
	if c == nil {
		return
	}
	defer c.Close()
	if r.Install(key, c, rand.Text(), current) {
		defer r.Remove(key, c)
		<-c.Done()
	}
}

func TestSinglePoolReconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := &Registry{}
	key := strings.Repeat("g", 32)
	var registrations atomic.Int32
	var retired atomic.Bool
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != RegistrationPath || r.Header.Get(PoolHeader) != "pool" || r.Header.Get(InstanceHeader) != "guest" || r.Header.Get(GenerationHeader) != "current" || r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "unauthorized", 401)
			return
		}
		registrations.Add(1)
		servePeer(first, w, r, "pool", func(context.Context) bool { return !retired.Load() })
	}))
	defer s.Close()
	defer first.Close()
	a := Agent{Pool: "pool", Instance: "guest", Generation: "current", Key: key, RootCA: testCA(s)}
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, "wss"+s.URL[5:]+RegistrationPath, echo, nil) }()
	until(t, func() bool { return first.Connected("pool") })
	err := tryRoundTrip(ctx, first, "pool")
	if err != nil {
		t.Fatal(err)
	}
	retired.Store(true)
	if _, err := first.open(ctx, "pool", first.Generation(ctx, "pool")); !errors.Is(err, ErrOffline) || first.Connected("pool") {
		t.Fatal("lost ownership while the transport is still open", err)
	}
	first.Disconnect("pool")
	retired.Store(false)
	until(t, func() bool { return first.Connected("pool") })
	if registrations.Load() != 2 {
		t.Fatal("unexpected registrations", registrations.Load())
	}
	if err = tryRoundTrip(ctx, first, "pool"); err != nil {
		t.Fatal(err)
	}
	if _, err = first.open(ctx, "unknown", rand.Text()); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	cancel()
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown hung")
	}
	until(t, func() bool { return !first.Connected("pool") })
	if _, err = first.open(ctx, "pool", first.Generation(ctx, "pool")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPrivateLinkTrust(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer srv.Close()
	a := Agent{RootCA: "bad"}
	if _, err := a.httpClient(); err == nil {
		t.Fatal("invalid trust bundle accepted")
	}
	a.RootCA = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	client, err := a.httpClient()
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	other := httptest.NewTLSServer(http.NotFoundHandler())
	defer other.Close()
	a.RootCA = ""
	untrusted, _ := a.httpClient()
	if resp, err := untrusted.Get(other.URL); err == nil {
		resp.Body.Close()
		t.Fatal("untrusted private origin accepted")
	}
}
