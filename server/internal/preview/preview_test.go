package preview_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	preview "github.com/cocofhu/grasp/internal/preview"
	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"

	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestPreviewServiceCRUD(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})

	rec := mcp.PreviewPort{
		RunID: "r1", NodeID: "n1", Port: 3000, Label: "web",
		ProxyURL: "/preview/r1/n1/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	if err := svc.ReplacePreview(rec); err != nil {
		t.Fatal(err)
	}
	active, err := svc.ActivePreview("r1", "n1")
	if err != nil || active == nil || active.Port != 3000 || active.Kind != mcp.PreviewKindPort {
		t.Fatalf("active: %+v err=%v", active, err)
	}
	if none, err := svc.ActivePreview("r1", "missing"); err != nil || none != nil {
		t.Fatalf("missing node: %+v err=%v", none, err)
	}
	got, ok := svc.GetPreviewPort("r1", "n1", 3000)
	if !ok || got.Label != "web" {
		t.Fatalf("get: %+v ok=%v", got, ok)
	}
	if _, ok := svc.GetPreviewPort("r1", "n1", 9999); ok {
		t.Fatal("missing port should be false")
	}

	rec.Label = "web2"
	rec.Healthy = false
	if err := svc.ReplacePreview(rec); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetPreviewPort("r1", "n1", 3000)
	if got.Label != "web2" {
		t.Fatalf("replace update label=%q", got.Label)
	}
	if err := svc.UpdatePreviewHealth("r1", "n1", 3000, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdatePreviewHost("r1", "n1", 3000, "http://10.0.0.1:3000"); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetPreviewPort("r1", "n1", 3000)
	if !got.Healthy || got.Host != "http://10.0.0.1:3000" {
		t.Fatalf("after updates: %+v", got)
	}
}

func TestPreviewServiceKeepsOneRegistrationPerSandbox(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	first := mcp.PreviewPort{
		RunID: "r1", NodeID: "node-a", SandboxName: "sb-1", Port: 3000,
		ProxyURL: "/preview/r1/node-a/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	second := first
	second.NodeID = "node-b"
	second.Port = 4000
	second.ProxyURL = "/preview/r1/node-b/4000/"
	second.RegisteredAt = time.Now().Add(time.Second)
	if err := svc.ReplacePreview(first); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(second); err != nil {
		t.Fatal(err)
	}
	old, err := svc.ActivePreview("r1", "node-a")
	if err != nil || old != nil {
		t.Fatalf("old sandbox registration=%+v err=%v", old, err)
	}
	current, err := svc.ActivePreview("r1", "node-b")
	if err != nil || current == nil || current.Port != 4000 {
		t.Fatalf("current sandbox registration=%+v err=%v", current, err)
	}
	active, err := svc.ActivePreviewForSandbox("sb-1")
	if err != nil || active == nil || active.NodeID != "node-b" || active.Port != 4000 {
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
		RunID: "r1", NodeID: "n1", Kind: mcp.PreviewKindURL, URL: "https://example.test/app",
		Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(mcp.PreviewPort{
		RunID: "r1", NodeID: "n1", SandboxName: "sb-1", Port: 3000,
		Healthy: true, RegisteredAt: time.Now().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	current, err := svc.ActivePreview("r1", "n1")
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
	if name, ok := svc.SandboxForRunNode("r", "n"); ok || name != "" {
		t.Fatalf("no sandbox row: %q ok=%v", name, ok)
	}
}

func TestPreviewServiceWithFakeGateway(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	fg := sandboxtest.New(t)
	fg.Seed("sb-prev")
	mgr := sandbox.NewManager(fg.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	bsvc := browser.New(&previewSbxExec{}, browser.Config{})
	bsvc.SetReadyProbe(func(context.Context, string) bool { return true })
	svc := previewtest.New(db, mgr, preview.Options{ShowDesktopURL: bsvc.ShowURL})

	ip, err := svc.ContainerIP(context.Background(), "sb-prev")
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
	fg.SetEndpoints("sb-prev", map[string]string{
		"session": "127.0.0.1:34567",
		"ssh":     "127.0.0.1:2222",
		"3000":    hostPort,
	})
	up, ok := svc.PreviewUpstream(context.Background(), "sb-prev", 3000)
	if !ok || up != "http://"+hostPort {
		t.Fatalf("PreviewUpstream = %q ok=%v", up, ok)
	}
	if !svc.ProbeHTTPPort(context.Background(), "sb-prev", 3000) {
		t.Fatal("expected healthy probe")
	}
	if svc.ProbeHTTPPort(context.Background(), "missing", 3000) {
		t.Fatal("missing sandbox probe should fail")
	}
	if _, err := svc.DetachedListener(context.Background(), "sb-prev", 3000); err != nil {
		t.Logf("detached check (may need exec hook): %v", err)
	}

	row := models.Sandbox{
		Name: "sb-prev", RunID: "run-p", NodeID: "node-p",
		Purpose: "run", Status: "running",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	name, ok := svc.SandboxForRunNode("run-p", "node-p")
	if !ok || name != "sb-prev" {
		t.Fatalf("SandboxForRunNode = %q ok=%v", name, ok)
	}

	svc.ShowPreviewOnDesktop("sb-prev", 0) // no port: no-op
	svc.ShowPreviewOnDesktop("sb-prev", 3000)
	time.Sleep(50 * time.Millisecond)
}

func TestPreviewServiceDirectPreview(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	run := models.Run{
		ID: "run-d", Status: "running",
		Graph: models.Graph{Nodes: []models.Node{
			agentNode("n1", "预览", testReviewCaps),
			agentNode("n2", "实现", testAutoCaps),
		}},
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !svc.DirectPreview("run-d", "n1") {
		t.Fatal("set_preview Agent should be direct")
	}
	if svc.DirectPreview("run-d", "n2") {
		t.Fatal("Agent without set_preview is not direct")
	}
	if svc.DirectPreview("missing", "n1") {
		t.Fatal("missing run")
	}
}

type previewSbxExec struct{}

func (previewSbxExec) Exec(context.Context, string, time.Duration, ...string) (string, error) {
	return "", nil
}
