package resident

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestRuntimeResolvesLocalAdaptersAndFailsWhenUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-key" {
			http.Error(w, "unauthorized", 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "retained", "status": "running", "runnerOnline": true, "runtimeBinding": "launch-retained", "workspaceDir": "/root/workspace", "endpoints": map[string]string{"session": "127.0.0.1:8765", "ide": "127.0.0.1:8744"}})
	}))
	t.Cleanup(server.Close)
	g := sandboxtest.Client(server.URL, "synthetic-key")
	t.Cleanup(func() { _ = g.Close() })
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	s.mgr = gateway.NewManager(g, gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	row := sandboxschema.Sandbox{ProjectOwner: "alice", ProjectID: "transport", Status: "running", Name: "gw_local_cmV0YWluZWQ", Token: "persisted-token", SupportsACP: true, SupportsIDE: true}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	// The saved service flags carry no addresses. Resolve the live allocation.
	host, port, token, err := s.acpConnection(context.Background(), row.ID)
	if err != nil || host != "127.0.0.1" || port == 0 || token != row.Token {
		t.Fatalf("stale ACP connection retained: %s:%d token-match=%t err=%v", host, port, token == row.Token, err)
	}
	ide, password, err := s.IDEUpstream(t.Context(), row.ID, row.ProjectOwner)
	if err != nil || ide == nil || password != row.Token {
		t.Fatal("missing IDE stream", err)
	}
	if c, err := ide(t.Context()); err == nil {
		_ = c.Close()
		t.Fatal("used advertised IDE address")
	}
	view, err := s.GetView(context.Background(), row.ID)
	if err != nil || view == nil || !view.HasACP || !view.HasCodeServer {
		t.Fatalf("server-local endpoints were not identified: %+v %v", view, err)
	}
	server.Close()
	var staleProbes atomic.Int32
	stalePreview := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		staleProbes.Add(1)
		w.Header().Set("X-Grasp-Upstream", "5173")
	}))
	t.Cleanup(stalePreview.Close)
	preview := preview.New(nil, s.mgr, preview.Options{})
	if base, healthy := preview.ProbeRegisteredPort(context.Background(), previewtypes.PreviewPort{SandboxName: row.Name, URL: stalePreview.URL, Port: 5173}); healthy || base != nil || staleProbes.Load() != 0 {
		t.Fatalf("preview probed a stale local endpoint: base=%v healthy=%t probes=%d", base, healthy, staleProbes.Load())
	}
	if _, _, _, err := s.acpConnection(context.Background(), row.ID); err == nil {
		t.Fatal("ACP fell back to a retired adapter")
	}
	if _, _, _, err := s.acpConnection(context.Background(), row.ID); err == nil {
		t.Fatal("ACP proxy fell back to a retired adapter")
	}
	if _, _, err := s.IDEUpstream(t.Context(), row.ID, row.ProjectOwner); err == nil {
		t.Fatal("IDE fell back to a retired adapter")
	}
	row.Name = "gw_removed_cmV0YWluZWQ"
	if err := s.db.Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.acpConnection(context.Background(), row.ID); err == nil {
		t.Fatal("removed gateway binding fell back to a retired adapter")
	}
	if _, _, err := s.IDEUpstream(t.Context(), row.ID, row.ProjectOwner); err == nil {
		t.Fatal("removed gateway binding fell back to a retired IDE adapter")
	}
}

func TestSessionConnectionResolvesMissingSessionOnce(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "no-session", "status": "running", "workspaceDir": "/root/workspace"})
	}))
	t.Cleanup(server.Close)
	g := sandboxtest.Client(server.URL, "fixture")
	t.Cleanup(func() { _ = g.Close() })
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	s.mgr = gateway.NewManager(g, gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	row := sandboxschema.Sandbox{Name: sandboxtest.LocalID("no-session"), Status: "running", SupportsACP: true}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if addr, _, _, err := s.acpConnection(t.Context(), row.ID); err == nil || addr != "" || calls.Load() != 1 {
		t.Fatalf("missing session resolved to %q, err=%v, requests=%d", addr, err, calls.Load())
	}
}
