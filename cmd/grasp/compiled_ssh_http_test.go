package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/internal/plugintest"
)

// Run the same login, public key, terminal and IDE checks with the listener
// disabled and with the entire gateway directory removed from the build.
func TestCompiledSSHAccessWithoutListener(t *testing.T) {
	cfg := compiledIntegrationConfig(t)
	core := openPreviewInstallation(t, cfg)
	_, access := openSSHSandbox(t, core, cfg, nil)
	if err := core.features.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.features.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	access.checkOffline(t)
	access.checkTools(t)
}

type sandboxAccess struct {
	*sandboxTestServer
	cookie string
}

func (s sandboxAccess) get(t *testing.T, path string, want int) string {
	t.Helper()
	return s.request(t, http.MethodGet, path, nil, want)
}

func (s sandboxAccess) request(t *testing.T, method, path string, body io.Reader, want int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, s.server.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", s.cookie)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer closePreviewTestResource(t, resp.Body)
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s %s: want %d, got %d %s %v", method, path, want, resp.StatusCode, data, err)
	}
	return string(data)
}

const gatewayPath = "/api/ssh-gateway"

func (s sandboxAccess) checkOffline(t *testing.T) {
	t.Helper()
	if !plugintest.Selected("ssh-gateway") {
		s.get(t, gatewayPath, http.StatusNotFound)
		return
	}
	if body := s.get(t, gatewayPath, http.StatusOK); body != `{"enabled":false}` {
		t.Fatalf("disabled gateway: %s", body)
	}
}

type gatewayStatus struct {
	Enabled, Allowed, HasKey, AdminsOnly bool
	Port                                 int
	HostKeyFingerprint                   string
}

func (s sandboxAccess) status(t *testing.T) gatewayStatus {
	t.Helper()
	var status gatewayStatus
	if err := json.Unmarshal([]byte(s.get(t, gatewayPath, http.StatusOK)), &status); err != nil {
		t.Fatal(err)
	}
	return status
}

func (s sandboxAccess) checkKeys(t *testing.T, other sandboxAccess) {
	t.Helper()
	const path = "/api/me/ssh-keys"
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	body := strings.NewReader(`{"publicKey":"` + line + `","name":"test laptop"}`)
	result := s.request(t, http.MethodPost, path, body, http.StatusCreated)
	var created struct{ ID uint }
	if err := json.Unmarshal([]byte(result), &created); err != nil || created.ID == 0 {
		t.Fatalf("created public key: %s", result)
	}
	fingerprint := ssh.FingerprintSHA256(key)
	if !strings.Contains(s.get(t, path, http.StatusOK), fingerprint) ||
		strings.Contains(other.get(t, path, http.StatusOK), fingerprint) {
		t.Fatal("public key list did not respect account ownership")
	}
	target := fmt.Sprintf("%s/%d", path, created.ID)
	other.request(t, http.MethodDelete, target, nil, http.StatusNotFound)
	s.request(t, http.MethodDelete, target, nil, http.StatusOK)
	if strings.Contains(s.get(t, path, http.StatusOK), fingerprint) {
		t.Fatal("deleted key still listed")
	}
}

func (s sandboxAccess) checkTools(t *testing.T) {
	t.Helper()
	other := sandboxAccess{s.sandboxTestServer, s.login(t, "bob")}
	s.checkKeys(t, other)
	const workspace = "/?folder=/root/workspace"
	ide := fmt.Sprintf("/sandbox/%d%s", s.sandbox.ID, workspace)
	if got := s.get(t, ide, http.StatusOK); got != workspace {
		t.Fatalf("IDE upstream received %q", got)
	}
	terminal := fmt.Sprintf("/api/sandboxes/%d/terminal", s.sandbox.ID)
	s.echoTerminal(t, terminal)
	other.get(t, ide, http.StatusNotFound)
	other.get(t, terminal, http.StatusNotFound)
}

func (s sandboxAccess) echoTerminal(t *testing.T, path string) {
	t.Helper()
	target := "ws" + strings.TrimPrefix(s.server.URL, "http") + path
	header := http.Header{"Origin": {s.server.URL}, "Cookie": {s.cookie}}
	conn, resp, err := websocket.DefaultDialer.DialContext(t.Context(), target, header)
	if resp != nil {
		defer closePreviewTestResource(t, resp.Body)
	}
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("terminal upgrade: %v %v", resp, err)
	}
	defer closePreviewTestResource(t, conn)
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	const input = "terminal-echo"
	if err := conn.WriteJSON(map[string]string{"type": "input", "data": input}); err != nil {
		t.Fatal(err)
	}
	kind, data, err := conn.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(data) != input {
		t.Fatalf("terminal echo: %d %q %v", kind, data, err)
	}
}
