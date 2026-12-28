package daemon

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"backend/internal/desktop"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
)

func TestRuntimePrivateAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	guest := link.Agent{Generation: "current", Pool: "pool", Instance: "one", Key: rand.Text() + rand.Text()}
	var reg link.Registry
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.RegistrationPath || r.Header.Get(link.InstanceHeader) != guest.Instance {
			http.Error(w, "denied", 401)
			return
		}
		linktest.Register(&reg, w, r, guest.Binding())
	}))
	defer srv.Close()
	guest.RootCA = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	defer reg.Close()
	done := make(chan error, 1)
	dir := t.TempDir()
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) })
	go func() {
		done <- run(ctx, api, guest, "wss"+srv.URL[5:]+link.RegistrationPath, func() (bool, string) { return true, "chat" }, dir)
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
		return linktest.Request(ctx, &reg, guest.Binding(), link.Target{Service: link.Session})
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
	conn, err := linktest.Request(ctx, &reg, guest.Binding(), link.Target{Service: link.Activity})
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

func TestActivityReportsBackgroundAndUnknownSeparately(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   byte
	}{
		{"", 0}, {"chat", 1}, {"queue:one", 1}, {"turn:two", 1},
		{"background", 2}, {"unreachable", 3}, {"binding", 3},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			rt := runtime{activity: func() (bool, string) { return tc.reason != "", tc.reason }}
			serve, _, err := rt.open(t.Context(), link.Target{Service: link.Activity})
			if err != nil {
				t.Fatal(err)
			}
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			go serve(server)
			var got [1]byte
			if _, err := io.ReadFull(client, got[:]); err != nil || got[0] != tc.want {
				t.Fatalf("activity %q = %d, want %d: %v", tc.reason, got[0], tc.want, err)
			}
		})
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
	t.Setenv(link.RunnerKeyEnv, "short")
	t.Setenv(link.InstanceEnv, "guest")
	if err := Run(http.NotFoundHandler(), nil); err == nil {
		t.Fatal("accepted partial registration")
	}
	if _, ok := os.LookupEnv(link.RunnerKeyEnv); ok {
		t.Fatal("credential remains in child environment")
	}
}

func TestEditorUsesPrivateWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "project")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	t.Setenv("WORKSPACE_DIR", workspace)
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	report := filepath.Join(root, "started")
	t.Setenv("EDITOR_TEST_REPORT", report)
	const fake = `#!/bin/sh
for last do :; done
printf '%s\n%s\n' "$PWD" "$last" > "$EDITOR_TEST_REPORT"
`
	if err := os.WriteFile(filepath.Join(root, "code-server"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	e := editor{ctx: t.Context(), dir: root}
	socket, err := e.start()
	if err != nil {
		t.Fatal(err)
	}
	e.wg.Wait()
	got, err := os.ReadFile(report)
	if err != nil || string(got) != filepath.Dir(socket)+"\n"+workspace+"\n" {
		t.Fatalf("editor cwd and workspace = %q, err=%v", got, err)
	}
}

func TestActivityProtectsUserControl(t *testing.T) {
	now := time.Now()
	paths := desktop.Paths{RunDir: t.TempDir()}
	store := desktop.NewControlStore(paths, func() time.Time { return now })
	rt := runtime{control: store, activity: func() (bool, string) { return true, "background" }}
	check := func(want byte) {
		t.Helper()
		if got := rt.activityStatus(); got != want {
			t.Fatalf("activity=%d want %d", got, want)
		}
	}
	check(link.ActivityBackground)
	for _, client := range []string{"a", "b"} {
		if _, err := store.Set(desktop.HolderUser, client); err != nil {
			t.Fatal(err)
		}
	}
	check(link.ActivityInteraction)
	if _, err := store.Set(desktop.HolderAgent, "a"); err != nil {
		t.Fatal(err)
	}
	check(link.ActivityInteraction)
	now = now.Add(desktop.ControlTTL)
	check(link.ActivityBackground)
}

func TestTerminalActivityEndsWithLastStream(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/sshd"); errors.Is(err, os.ErrNotExist) {
		t.Skip("terminal service requires sshd")
	}
	rt := runtime{activity: func() (bool, string) { return false, "" }}
	open := func(target link.Service) func() {
		t.Helper()
		_, end, err := rt.open(t.Context(), link.Target{Service: target})
		if err != nil {
			t.Fatal(err)
		}
		return end
	}
	open(link.SSH)
	if rt.activityStatus() != link.ActivityIdle {
		t.Fatal("internal SSH counted as a terminal")
	}
	a, b := open(link.Terminal), open(link.Terminal)
	a()
	if rt.activityStatus() != link.ActivityInteraction {
		t.Fatal("missed second terminal")
	}
	b()
	if rt.activityStatus() != link.ActivityIdle {
		t.Fatal("closed terminal retained the workspace")
	}
}
