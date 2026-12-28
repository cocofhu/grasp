package preview_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	preview "github.com/cocofhu/grasp/plugins/preview"
	previewtest "github.com/cocofhu/grasp/plugins/preview/previewtest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

type previewResident struct{ row sandboxrecord.Resident }

func (r *previewResident) GetContext(ctx context.Context, id uint) (*sandboxrecord.Resident, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if id != r.row.ID {
		return nil, nil
	}
	return &r.row, nil
}

func TestPreviewUsesInjectedResidentLookup(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	chat := conversationschema.Conversation{
		ID: "chat", UserID: "owner", ProjectID: "project", SandboxID: 73, Status: sessionstate.Running,
	}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	// The allocation exists only in the provider installed by Sandbox.
	lookup := &previewResident{row: sandboxrecord.Resident{
		ID: chat.SandboxID, ProjectID: chat.ProjectID, ProjectOwner: chat.UserID,
		Name: "provider-only", Status: sandboxstate.SandboxStatusRunning,
	}}
	bindings := previewtest.Bindings(db)
	bindings.Residents = lookup
	svc := previewtest.New(db, nil, preview.Options{Allocation: bindings.Allocation})
	if row, ok := svc.ConversationPreviewSession(chat.ID, chat.UserID); !ok || row.Name != lookup.row.Name {
		t.Fatalf("missing provided resident: %+v ok=%t", row, ok)
	}
	lookup.row.ProjectOwner = "other"
	if _, ok := svc.ConversationPreviewSession(chat.ID, chat.UserID); ok {
		t.Fatal("preview reused a binding after the resident changed owner")
	}
}

func TestPreviewServiceCRUD(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})

	rec := previewtypes.PreviewPort{
		SessionID: "r1", Port: 3000, Label: "web",
		ProxyURL: "/preview/r1/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	if err := svc.ReplacePreview(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	active, err := svc.ActivePreview("r1")
	if err != nil || active == nil || active.Port != 3000 || active.Label != "web" || active.Kind != previewtypes.PreviewPortKindPort {
		t.Fatalf("active: %+v err=%v", active, err)
	}
	if none, err := svc.ActivePreview("missing"); err != nil || none != nil {
		t.Fatalf("missing session: %+v err=%v", none, err)
	}
	rec.Label = "web2"
	rec.Healthy = false
	if err := svc.ReplacePreview(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	got, err := svc.ActivePreview("r1")
	if err != nil || got == nil || got.Label != "web2" || got.Healthy {
		t.Fatalf("replace registration: %+v, %v", got, err)
	}
	if err := svc.UpdatePreviewHealth(got.RegistrationID, true); err != nil {
		t.Fatal(err)
	}
	if active.RegistrationID == 0 || active.RegistrationID == got.RegistrationID {
		t.Fatal("replacement reused the old registration")
	}
	if err := svc.UpdatePreviewHealth(active.RegistrationID, false); err != nil {
		t.Fatal(err)
	}
	got, err = svc.ActivePreview("r1")
	if err != nil || got == nil || !got.Healthy || got.Label != "web2" {
		t.Fatalf("after updates: %+v", got)
	}
}

func TestPreviewServiceKeepsRegistrationsPerChat(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	first := previewtypes.PreviewPort{
		SessionID: "r1", SandboxName: "sb-1", Port: 3000,
		ProxyURL: "/preview/r1/3000/", Healthy: true, RegisteredAt: time.Now(),
	}
	second := first
	second.SessionID = "r2"
	second.Port = 4000
	second.ProxyURL = "/preview/r2/4000/"
	second.RegisteredAt = time.Now().Add(time.Second)
	if err := svc.ReplacePreview(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(t.Context(), second); err != nil {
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
}

func TestPreviewServiceReplacesExternalPreviewWithSandboxPreview(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := previewtest.New(db, nil, preview.Options{})
	if err := svc.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: "r1", Kind: previewtypes.PreviewPortKindURL, URL: "https://example.test/app",
		Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReplacePreview(t.Context(), previewtypes.PreviewPort{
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

	if app, ok := svc.ProbeRegisteredPort(t.Context(), previewtypes.PreviewPort{RegistrationID: 1, Kind: previewtypes.PreviewPortKindPort, SessionID: "chat", SandboxName: "x", Port: 80}); ok || app != nil {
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
	fg.RuntimeBinding = "launch-preview"
	fg.Seed(sandboxtest.LocalID("sb-prev"))
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	svc := previewtest.New(db, mgr, preview.Options{})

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
	dial, err := mgr.ApplicationDialer(t.Context(), sandboxtest.LocalID("sb-prev"), 3000)
	if err != nil {
		t.Fatal(err)
	}
	c, err := dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RemoteAddr().String(); got != hostPort {
		t.Fatalf("service target = %s, want %s", got, hostPort)
	}
	_ = c.Close()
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
	row := sandboxschema.Sandbox{Name: sandboxtest.LocalID("sb-prev"), ProjectID: project, ProjectOwner: "user", Status: "running"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: "session", UserID: "user", ProjectID: project, SandboxID: row.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	name, ok := svc.SandboxForSession("session")
	if !ok || name != sandboxtest.LocalID("sb-prev") {
		t.Fatalf("SandboxForSession = %q ok=%v", name, ok)
	}
}

func TestProbeRequiresCurrentSandboxEndpoint(t *testing.T) {
	var hits, currentHits atomic.Int32
	stale := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("X-Grasp-Upstream", "5173")
	}))
	defer stale.Close()
	current := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		currentHits.Add(1)
		w.Header().Set("X-Grasp-Upstream", "5173")
	}))
	defer current.Close()
	fg := sandboxtest.New(t)
	fg.RuntimeBinding = "launch-preview"
	id := sandboxtest.LocalID("preview-probe")
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	db := databasetest.TemporarySQLite(t)
	row := sandboxschema.Sandbox{Name: id, ProjectID: "test", ProjectOwner: "user", Status: "running"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: "chat", UserID: row.ProjectOwner, ProjectID: row.ProjectID, SandboxID: row.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	svc := previewtest.New(db, mgr, preview.Options{})
	{
		rec := previewtypes.PreviewPort{SandboxName: id, Port: 5173}
		if host, ok := svc.ProbeRegisteredPort(t.Context(), rec); ok || host != nil || hits.Load() != 0 {
			t.Fatalf("missing endpoint used saved registration: %v, healthy=%t hits=%d", host, ok, hits.Load())
		}
	}
	fg.Seed(id)
	rec := previewtypes.PreviewPort{SessionID: "chat", SandboxName: id, Port: 5173}
	if err := svc.ReplacePreview(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.ActivePreview(rec.SessionID)
	if err != nil || saved == nil {
		t.Fatalf("registration: %+v %v", saved, err)
	}
	fg.SetEndpoints(id, map[string]string{"5173": stale.Listener.Addr().String()})
	if host, ok := svc.ProbeRegisteredPort(t.Context(), *saved); !ok || host.Target().Host != "127.0.0.1:5173" || hits.Load() != 1 || currentHits.Load() != 0 {
		t.Fatalf("initial endpoint: %v, healthy=%t hits=%d", host, ok, hits.Load())
	}
	fg.SetEndpoints(id, map[string]string{"5173": current.Listener.Addr().String()})
	if host, ok := svc.ProbeRegisteredPort(t.Context(), *saved); !ok || host.Target().Host != "127.0.0.1:5173" || hits.Load() != 1 || currentHits.Load() != 1 {
		t.Fatalf("current endpoint not used: %v, healthy=%t hits=%d", host, ok, hits.Load())
	}
}
