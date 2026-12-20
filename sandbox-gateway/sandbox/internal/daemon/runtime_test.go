package daemon

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestRuntimePrivateAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	guest := link.Agent{Pool: "pool", Instance: "one", Key: rand.Text() + rand.Text()}
	var reg link.Registry
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.RuntimePath || r.Header.Get(link.InstanceHeader) != guest.Instance {
			http.Error(w, "denied", 401)
			return
		}
		reg.Serve(w, r, guest.Binding())
	}))
	defer srv.Close()
	defer reg.Close()
	done := make(chan error, 1)
	dir := t.TempDir()
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) })
	go func() {
		done <- run(ctx, api, guest, []string{srv.URL}, func() (bool, string) { return true, "chat" }, dir)
	}()
	for !reg.Connected(guest.Binding()) {
		select {
		case err := <-done:
			t.Fatalf("exited early: %v", err)
		case <-ctx.Done():
			t.Fatal("guest offline")
		case <-time.After(5 * time.Millisecond):
		}
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return reg.Request(ctx, guest.Binding(), link.Target{Service: link.Session})
	}}}
	resp, err := client.Get("http://api.invalid/chats")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "/chats" {
		t.Fatal("missing response", err)
	}
	conn, err := reg.Request(ctx, guest.Binding(), link.Target{Service: link.Activity})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(conn)
	conn.Close()
	if err != nil || string(data) != "\x01" {
		t.Fatal("missing activity", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runtime did not stop")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		t.Fatal("retained socket directory", err)
	}
}

func TestEditorSocket(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e := editor{ctx: ctx, dir: t.TempDir()}
	e.socket = filepath.Join(e.dir, "test.sock")
	l, err := net.Listen("unix", e.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := e.dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.RemoteAddr().Network() != "unix" {
		t.Fatal("expected Unix connection")
	}
}

func TestNoPartialRegistration(t *testing.T) {
	t.Setenv(link.RuntimeKeyEnv, "short")
	t.Setenv(link.RuntimeInstanceEnv, "guest")
	if err := Run(http.NotFoundHandler(), nil); err == nil {
		t.Fatal("accepted partial registration")
	}
	if _, ok := os.LookupEnv(link.RuntimeKeyEnv); ok {
		t.Fatal("credential remains in child environment")
	}
}
