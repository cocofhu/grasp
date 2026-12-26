package link

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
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
	a := Agent{Pool: "demo", Key: "pool-secret"}
	if _, err := a.Endpoint("https://example.org/"); err == nil {
		t.Fatal("pool without a Runtime instance can register")
	}
	if err := a.Run(t.Context(), []string{"https://example.org"}, nil, nil); err == nil {
		t.Fatal("pool without a Runtime instance can dial")
	}
	a.Instance = "i"
	for _, u := range []string{"http://example.net", "https://server/a", "https://user@server", "https://s?q", "https://s#f", "http://localhost", "ws://127.0.0.1", "https://"} {
		if _, err := a.Endpoint(u); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
	if got, err := a.Endpoint("https://example.org/"); err != nil || got != "wss://example.org"+RuntimePath {
		t.Fatal(got, err)
	}
	if err := a.Run(t.Context(), []string{"https://s", "https://s/"}, nil, nil); err == nil {
		t.Error("duplicate servers")
	}
	if err := a.Run(t.Context(), nil, nil, nil); err == nil {
		t.Error("no server")
	}
	if got, err := a.Endpoint("http://[::1]"); err != nil || got != "ws://[::1]"+RuntimePath {
		t.Fatal(got, err)
	}
	a.Key = ""
	if _, err := a.Endpoint("https://s"); err == nil {
		t.Error("missing key")
	}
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
	c, err := r.Open(ctx, key)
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

func TestSeparateReplicas(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first, second := &Registry{}, &Registry{}
	var origins []string
	for _, reg := range []*Registry{first, second} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != RuntimePath || r.Header.Get(PoolHeader) != "pool" || r.Header.Get(InstanceHeader) != "guest" || r.Header.Get("Authorization") != "Bearer good" {
				http.Error(w, "unauthorized", 401)
				return
			}
			reg.Serve(w, r, "pool")
		}))
		defer s.Close()
		defer reg.Close()
		origins = append(origins, s.URL)
	}
	a := Agent{Key: "good", Pool: "pool", Instance: "guest"}
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx, origins, echo, nil) }()
	until(t, func() bool { return first.Connected("pool") && second.Connected("pool") })
	c, err := second.Open(ctx, "pool")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	first.Disconnect("pool")
	if _, err = io.WriteString(c, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(c, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	until(t, func() bool { return first.Connected("pool") })
	if err = tryRoundTrip(ctx, first, "pool"); err != nil {
		t.Fatal(err)
	}
	if _, err = first.Open(ctx, "unknown"); !errors.Is(err, ErrOffline) {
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
	until(t, func() bool { return !first.Connected("pool") && !second.Connected("pool") })
	if _, err = first.Open(ctx, "pool"); !errors.Is(err, context.Canceled) {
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
