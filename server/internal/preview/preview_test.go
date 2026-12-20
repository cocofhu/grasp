package preview_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/browser"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	preview "github.com/cocofhu/grasp/internal/preview"
	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func TestPreviewServiceCRUD(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})

	rec := mcp.PreviewPort{
		SessionID: "r1", Port: 3000, Label: "web",
		ProxyURL: "/preview/r1/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	if err := svc.ReplacePreview(rec); err != nil {
		t.Fatal(err)
	}
	active, err := svc.ActivePreview("r1")
	if err != nil || active == nil || active.Port != 3000 || active.Label != "web" || active.Kind != mcp.PreviewKindPort {
		t.Fatalf("active: %+v err=%v", active, err)
	}
	if none, err := svc.ActivePreview("missing"); err != nil || none != nil {
		t.Fatalf("missing session: %+v err=%v", none, err)
	}
	rec.Label = "web2"
	rec.Healthy = false
	if err := svc.ReplacePreview(rec); err != nil {
		t.Fatal(err)
	}
	got, err := svc.ActivePreview("r1")
	if err != nil || got == nil || got.Label != "web2" || got.Healthy {
		t.Fatalf("replace registration: %+v, %v", got, err)
	}
	if err := svc.UpdatePreviewHealth("r1", 3000, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdatePreviewHost("r1", 3000, "http://10.0.0.1:3000"); err != nil {
		t.Fatal(err)
	}
	got, err = svc.ActivePreview("r1")
	if err != nil || got == nil || !got.Healthy || got.Host != "http://10.0.0.1:3000" {
		t.Fatalf("after updates: %+v", got)
	}
}

func TestPreviewServiceKeepsRegistrationsPerChat(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	first := mcp.PreviewPort{
		SessionID: "r1", SandboxName: "sb-1", Port: 3000, InjectorPort: 18081,
		ProxyURL: "/preview/r1/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	second := first
	second.SessionID = "r2"
	second.InjectorPort = 0
	second.Port = 4000
	second.ProxyURL = "/preview/r2/4000/"
	second.RegisteredAt = time.Now().Add(time.Second)
	if err := svc.ReplacePreview(first); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(second); err != nil {
		t.Fatal(err)
	}
	old, err := svc.ActivePreview("r1")
	if err != nil || old == nil || old.Port != 3000 {
		t.Fatalf("old sandbox registration=%+v err=%v", old, err)
	}
	current, err := svc.ActivePreview("r2")
	if err != nil || current == nil || current.Port != 4000 {
		t.Fatalf("current sandbox registration=%+v err=%v", current, err)
	}
	active, err := svc.ActivePreviewForSandbox("sb-1")
	if err != nil || active == nil || active.SessionID != "r1" || active.Port != 3000 {
		t.Fatalf("active sandbox registration=%+v err=%v", active, err)
	}
	if none, err := svc.ActivePreviewForSandbox(""); err != nil || none != nil {
		t.Fatalf("empty sandbox name: %+v err=%v", none, err)
	}
}

func TestPreviewServiceReplacesExternalPreviewWithSandboxPreview(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	if err := svc.ReplacePreview(mcp.PreviewPort{
		SessionID: "r1", Kind: mcp.PreviewKindURL, URL: "https://example.test/app",
		Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(mcp.PreviewPort{
		SessionID: "r1", SandboxName: "sb-1", Port: 3000,
		Healthy: true, RegisteredAt: time.Now().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	current, err := svc.ActivePreview("r1")
	if err != nil || current == nil || current.Port != 3000 {
		t.Fatalf("active preview=%+v err=%v", current, err)
	}
}

func TestPreviewServiceNilManagerPaths(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})

	svc.ShowPreviewOnDesktop("", 3000)
	svc.ShowPreviewOnDesktop("sb", 3000) // no-op without browser

	if _, err := svc.ContainerIP(context.Background(), "x"); err == nil {
		t.Fatal("nil mgr should error")
	}
	if _, ok := svc.PreviewUpstream(context.Background(), "x", 80); ok {
		t.Fatal("nil mgr upstream should fail")
	}
	if svc.ProbeHTTPPort(context.Background(), "x", 80) {
		t.Fatal("nil mgr probe should be false")
	}
	if pid, err := svc.DetachedListener(context.Background(), "x", 80); err != nil || pid != 0 {
		t.Fatalf("detached check nil mgr: pid=%d err=%v", pid, err)
	}
	if name, ok := svc.SandboxForSession("r"); ok || name != "" {
		t.Fatalf("no sandbox row: %q ok=%v", name, ok)
	}
}

func TestPreviewServiceWithFakeGateway(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	fg := sandboxtest.New(t)
	fg.Seed(sandboxtest.LocalID("sb-prev"))
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	bsvc := browser.New(&previewSbxExec{}, browser.Config{})
	bsvc.SetReadyProbe(func(context.Context, string, string) bool { return true })
	svc := previewtest.New(db, mgr, preview.Options{ShowDesktopURL: bsvc.ShowURL})

	ip, err := svc.ContainerIP(context.Background(), sandboxtest.LocalID("sb-prev"))
	if err != nil {
		t.Fatalf("ContainerIP: %v", err)
	}
	if ip == "" {
		t.Fatal("empty ContainerIP")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	hostPort := srv.Listener.Addr().String()
	fg.SetEndpoints(sandboxtest.LocalID("sb-prev"), map[string]string{
		"session": "127.0.0.1:34567",
		"ssh":     "127.0.0.1:2222",
		"3000":    hostPort,
	})
	up, ok := svc.PreviewUpstream(context.Background(), sandboxtest.LocalID("sb-prev"), 3000)
	if !ok || up != "http://"+hostPort {
		t.Fatalf("PreviewUpstream = %q ok=%v", up, ok)
	}
	if !svc.ProbeHTTPPort(context.Background(), sandboxtest.LocalID("sb-prev"), 3000) {
		t.Fatal("expected healthy probe")
	}
	if svc.ProbeHTTPPort(context.Background(), "missing", 3000) {
		t.Fatal("missing sandbox probe should fail")
	}
	if _, err := svc.DetachedListener(context.Background(), sandboxtest.LocalID("sb-prev"), 3000); err != nil {
		t.Logf("detached check (may need exec hook): %v", err)
	}

	project := "f"
	row := sandboxschema.Sandbox{Name: sandboxtest.LocalID("sb-prev"), ProjectID: &project, ProjectOwner: "user", Status: "running"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: "session", UserID: "user", ProjectID: project, SandboxID: row.ID, Status: models.ConversationStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	name, ok := svc.SandboxForSession("session")
	if !ok || name != sandboxtest.LocalID("sb-prev") {
		t.Fatalf("SandboxForSession = %q ok=%v", name, ok)
	}

	svc.ShowPreviewOnDesktop(sandboxtest.LocalID("sb-prev"), 0) // no port: no-op
	svc.ShowPreviewOnDesktop(sandboxtest.LocalID("sb-prev"), 3000)
	time.Sleep(50 * time.Millisecond)
}

type previewSbxExec struct{}

func (previewSbxExec) Exec(context.Context, string, time.Duration, ...string) (string, error) {
	return "", nil
}

func (previewSbxExec) EndpointAddr(_ context.Context, _, key string) (string, error) {
	return map[string]string{"cdp": "127.0.0.1:19222", "novnc": "127.0.0.1:16080"}[key], nil
}

func TestProbeRequiresCurrentSandboxEndpoint(t *testing.T) {
	var hits atomic.Int32
	stale := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("X-Grasp-Upstream", "5173")
	}))
	defer stale.Close()
	current := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Grasp-Upstream", "5173")
	}))
	defer current.Close()
	fg := sandboxtest.New(t)
	id := sandboxtest.LocalID("preview-probe")
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	svc := previewtest.New(databasetest.TemporarySQLite(t), mgr, preview.Options{})
	for _, injector := range []int{0, 18081} {
		rec := mcp.PreviewPort{SandboxName: id, Host: stale.URL, Port: 5173, InjectorPort: injector}
		if host, ok := svc.ProbeRegisteredPort(t.Context(), rec); ok || host != "" || hits.Load() != 0 {
			t.Fatalf("missing endpoint used saved registration: %q, healthy=%t hits=%d", host, ok, hits.Load())
		}
	}
	fg.Seed(id)
	addr := strings.TrimPrefix(current.URL, "http://")
	fg.SetEndpoints(id, map[string]string{"5173": addr, "18081": addr})
	for _, injector := range []int{0, 18081} {
		rec := mcp.PreviewPort{SandboxName: id, Host: stale.URL, Port: 5173, InjectorPort: injector}
		if host, ok := svc.ProbeRegisteredPort(t.Context(), rec); !ok || host != current.URL || hits.Load() != 0 {
			t.Fatalf("current endpoint not used: %q, healthy=%t hits=%d", host, ok, hits.Load())
		}
	}
}
