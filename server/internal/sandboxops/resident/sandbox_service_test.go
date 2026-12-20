package resident

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/sandboxops/archive"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

// dockerState wraps a fake sandbox-gateway so the service tests can drive
// sandbox statuses without a real gateway or Docker. It keeps the field surface
// (acpPort/failRun/failPs) the tests were written against; setStatus translates
// docker-vocab statuses to the gateway's. A DB row's Name is the gateway id, so
// setStatus(name, …) registers/looks up sandboxes by that id.
type dockerState struct {
	fg      *sandboxtest.FakeGateway
	host    *mcp.Host
	acpPort int  // session-endpoint port for created/seeded sandboxes (0 -> 34567)
	failRun bool // when true, gateway Create returns an error
	failPs  bool // when true, gateway List returns an error
}

// setStatus registers/updates a sandbox by id with a gateway status. Docker
// vocab is translated ("exited" -> "stopped", "creating" -> "pending").
func (d *dockerState) setStatus(name, status string) {
	switch status {
	case "exited":
		status = "stopped"
	case "creating":
		status = "pending"
	}
	d.fg.SetStatus(name, status)
}

func newSandboxService(t *testing.T, db *gorm.DB, ds *dockerState) *SandboxService {
	t.Helper()
	fg := sandboxtest.New(t)
	fg.ACPPort = ds.acpPort
	fg.FailCreate = ds.failRun
	fg.FailList = ds.failPs
	ds.fg = fg
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace", InjectStore: gateway.NewBundleStore(), InjectAdvertise: "http://control.example"})
	skillsRoot := t.TempDir()
	skills := agentcatalogtest.New(skillsRoot)
	// Create an agent so sandbox starts can resolve a profile.
	if err := skills.Save(agentapi.Agent{Name: "agentA", AcpBackend: clicatalog.BackendCursor, ModelBinding: sandboxTestModelBinding(), Files: []agentapi.AgentFile{{Path: "rules/a.md", Content: "# a"}}}); err != nil {
		t.Fatal(err)
	}
	ds.host = mcp.NewHost(mcp.NewArtifactStore(artifact.New(db, 0).API()))
	s := NewSandboxService(db, mgr, skills, ds.host, SandboxOptions{
		MCPEndpoint:  "http://mcp.local",
		IdleTTL:      time.Minute,
		Max:          2,
		ModelBinding: sandboxTestModelResolver,
	}, ledgertest.Writer(db))
	s.conversationBridgeReady = bridgeAlwaysReady
	return s
}

func installRecoveryStorage(t *testing.T, s *SandboxService) {
	t.Helper()
	store, err := archive.NewLocal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	s.SetBackupStore(store)
	(&workspaceExec{archive: "archive"}).install(t)
}

// bridgeAlwaysReady stands in for a resumed guest whose bridge already serves.
func bridgeAlwaysReady(context.Context, *gateway.Sandbox) error { return nil }

func TestSandboxServiceDefaults(t *testing.T) {
	db := newTestDB(t)
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	skills := agentcatalogtest.New(t.TempDir())
	host := mcp.NewHost(mcp.NewArtifactStore(artifact.New(db, 0).API()))
	// Zero options -> defaults filled in.
	s := NewSandboxService(db, mgr, skills, host, SandboxOptions{}, ledgertest.Writer(db))
	if s.IdleTTL() <= 0 || s.MaxSandboxes() <= 0 {
		t.Fatalf("defaults not applied: %+v", s)
	}
}

func TestSandboxListGetView(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	if _, err := s.Get(999); err == nil {
		t.Fatal("get missing should error")
	}
	if _, err := s.GetView(ctx, 999); err == nil {
		t.Fatal("getview missing should error")
	}

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-t1"), Status: "running", ACPPort: 1, CodeServerPort: 2}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	ds.fg.SetEndpoints(row.Name, map[string]string{
		"session": "10.0.0.1:30101",
		"ide":     "10.0.0.1:30102",
		"ssh":     "10.0.0.1:22",
		"cdp":     "10.0.0.1:9222",
		"novnc":   "10.0.0.1:6080",
		"9222":    "10.0.0.1:9222",
		"6080":    "10.0.0.1:6080",
		"8080":    "10.0.0.1:30880",
	})

	got, err := s.Get(row.ID)
	if err != nil || got.Name != row.Name {
		t.Fatalf("get: %+v %v", got, err)
	}
	gv, err := s.GetView(ctx, row.ID)
	if err != nil || gv.ContainerStatus != "running" || !gv.HasACP || !gv.HasCodeServer {
		t.Fatalf("getview: %+v %v", gv, err)
	}
	if gv.Endpoints["session"] != "10.0.0.1:30101" || gv.Endpoints["ide"] != "10.0.0.1:30102" || gv.Endpoints["ssh"] != "10.0.0.1:22" {
		t.Fatalf("getview endpoints = %#v", gv.Endpoints)
	}
	if len(gv.Endpoints) != 3 {
		t.Fatalf("getview must only expose session/ide/ssh, got %#v", gv.Endpoints)
	}
	for _, banned := range []string{"cdp", "novnc", "9222", "6080", "8080"} {
		if _, ok := gv.Endpoints[banned]; ok {
			t.Fatalf("getview leaked sensitive endpoint %q: %#v", banned, gv.Endpoints)
		}
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].ContainerStatus != "running" {
		t.Fatalf("list containerStatus = %q, want running", list[0].ContainerStatus)
	}
	if list[0].Endpoints != nil {
		t.Fatalf("list must not attach endpoints, got %#v", list[0].Endpoints)
	}
}

func TestPublicSandboxEndpointsWhitelist(t *testing.T) {
	in := map[string]string{
		"session": "10.0.0.1:8765",
		"ide":     "10.0.0.1:8744",
		"ssh":     "10.0.0.1:22",
		"cdp":     "10.0.0.1:9222",
		"novnc":   "10.0.0.1:6080",
		"9222":    "10.0.0.1:9222",
		"6080":    "10.0.0.1:6080",
		"8080":    "10.0.0.1:8080",
	}
	got := publicSandboxEndpoints(in)
	if len(got) != 3 || got["session"] != "10.0.0.1:8765" || got["ide"] != "10.0.0.1:8744" || got["ssh"] != "10.0.0.1:22" {
		t.Fatalf("whitelist = %#v", got)
	}
	// Named key still dropped if the value is a sensitive host:port.
	got = publicSandboxEndpoints(map[string]string{"session": "203.0.113.10:9222", "ide": "203.0.113.10:8744"})
	if _, ok := got["session"]; ok || got["ide"] != "203.0.113.10:8744" || len(got) != 1 {
		t.Fatalf("sensitive value not filtered: %#v", got)
	}
	if got := publicSandboxEndpoints(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil in should yield empty map, got %#v", got)
	}
}

func TestSandboxGetViewEndpointsDegrade(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ep-fail"), Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	ds.fg.FailGet = true

	gv, err := s.GetView(ctx, row.ID)
	if err != nil {
		t.Fatalf("GetView should succeed when gateway Get fails: %v", err)
	}
	if gv.Endpoints == nil {
		t.Fatal("endpoints should be empty map, not nil")
	}
	if len(gv.Endpoints) != 0 {
		t.Fatalf("endpoints should be empty on gateway failure, got %#v", gv.Endpoints)
	}
	if gv.ContainerStatus != "unknown" {
		t.Fatalf("containerStatus = %q, want unknown", gv.ContainerStatus)
	}
}

func TestSandboxListBatchStatuses(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	running := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-run"), Status: "running"}
	exited := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ex"), Status: "stopped"}
	missing := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-gone"), Status: "running"}
	db.Create(running)
	db.Create(exited)
	db.Create(missing)
	ds.setStatus(running.Name, "running")
	ds.setStatus(exited.Name, "exited")
	// missing: no setStatus → not in map → not_found

	before := ds.fg.ListCalls
	list, err := s.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if ds.fg.ListCalls-before != 1 {
		t.Fatalf("List should trigger exactly one gateway list, got %d", ds.fg.ListCalls-before)
	}
	if len(list) != 3 {
		t.Fatalf("list len=%d", len(list))
	}
	byName := map[string]string{}
	for _, v := range list {
		byName[v.Name] = string(v.ContainerStatus)
	}
	if byName[running.Name] != "running" {
		t.Fatalf("running status = %q", byName[running.Name])
	}
	if byName[exited.Name] != "exited" {
		t.Fatalf("exited status = %q", byName[exited.Name])
	}
	if byName[missing.Name] != "not_found" {
		t.Fatalf("missing status = %q, want not_found", byName[missing.Name])
	}

	// GetView uses a single per-id status call (does not bump the list count).
	psBefore := ds.fg.ListCalls
	gv, err := s.GetView(ctx, running.ID)
	if err != nil || gv.ContainerStatus != "running" {
		t.Fatalf("getview: %+v %v", gv, err)
	}
	if ds.fg.ListCalls != psBefore {
		t.Fatal("GetView should not call the gateway list endpoint")
	}
}

func TestSandboxListDockerFailureDegrades(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failPs: true}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-a"), Status: "running"})
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-b"), Status: "running"})

	list, err := s.List(ctx)
	if err != nil {
		t.Fatalf("list should succeed on docker failure: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len=%d", len(list))
	}
	for _, v := range list {
		if v.ContainerStatus != "unknown" {
			t.Fatalf("%s status = %q, want unknown", v.Name, v.ContainerStatus)
		}
	}
}

func TestSandboxListFiftyBatchOnce(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	const n = 50
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("grasp-sb-perf-%02d", i)
		db.Create(&sandboxschema.Sandbox{Name: name, Status: "running"})
		ds.setStatus(name, "running")
	}

	before := ds.fg.ListCalls
	start := time.Now()
	list, err := s.List(ctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != n {
		t.Fatalf("list len=%d want %d", len(list), n)
	}
	if ds.fg.ListCalls-before != 1 {
		t.Fatalf("expected 1 gateway list, got %d", ds.fg.ListCalls-before)
	}
	// Stub is near-instant; keep a generous local bound well under the 2s P95 SLO.
	if elapsed > 2*time.Second {
		t.Fatalf("list took %v, want ≤ 2s", elapsed)
	}
	t.Logf("List(%d) took %v with %d gateway list call(s)", n, elapsed, ds.fg.ListCalls-before)
}

func TestSandboxStopDestroyCleanup(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	installRecoveryStorage(t, s)
	ctx := context.Background()

	r1 := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-a"), Status: "running"}
	db.Create(r1)
	ds.setStatus(r1.Name, "running")
	if err := s.Stop(ctx, r1.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	var got sandboxschema.Sandbox
	db.First(&got, r1.ID)
	if got.Status != "stopped" {
		t.Fatalf("stopped status = %s", got.Status)
	}

	r2 := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-b"), Status: "running"}
	db.Create(r2)
	if err := s.Destroy(ctx, r2.ID); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if err := db.First(&sandboxschema.Sandbox{}, r2.ID).Error; err != gorm.ErrRecordNotFound {
		t.Fatal("destroyed row should be gone")
	}
	if e := s.Stop(ctx, 999); e == nil {
		t.Fatal("stop missing should error")
	}
	if e := s.Destroy(ctx, 999); e == nil {
		t.Fatal("destroy missing should error")
	}

	// CleanupIdle saves only the running project, ignoring unowned guests.
	projectID := "bulk"
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-c"), ProjectID: &projectID, ProjectOwner: "alice", Status: "running"})
	ds.setStatus("grasp-sb-c", "running")
	result, err := s.CleanupIdle(ctx, "alice")
	if err != nil || result.Stopped != 1 || result.Failed != 0 || result.Skipped != 0 {
		t.Fatalf("cleanup result=%+v err=%v", result, err)
	}
}

func TestSandboxSweeper(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	installRecoveryStorage(t, s)
	ctx := context.Background()

	past := time.Now().Add(-time.Hour)
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-old"), Status: "running", LastActiveAt: &past})
	ds.setStatus("grasp-sb-old", "running")
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-keep"), Status: "running"})
	s.sweepOnce(ctx)
	var n int64
	db.Model(&sandboxschema.Sandbox{}).Count(&n)
	if n != 2 {
		t.Fatalf("sweeper removed durable recovery row: %d", n)
	}
	var kept sandboxschema.Sandbox
	db.Where("name = ?", sandboxtest.LocalID("grasp-sb-old")).First(&kept)
	if kept.Status != "running" || len(kept.RecoveryPoints) != 0 {
		t.Fatalf("idle Docker sandbox was reclaimed: %+v", kept)
	}

	// RunSweeper respects context cancellation.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	s.RunSweeper(cctx) // returns immediately
}

func TestSandboxReconcileRetainsStoppedRecovery(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	const name = "gw-stopped-project"
	row := sandboxschema.Sandbox{Name: name, ProjectID: new("saved-project"), ProjectOwner: "alice", Status: models.SandboxStatusStopped}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(name, "stopped")
	s.ReconcileOnStartup(ctx)
	if err := db.Where("name = ?", name).First(&sandboxschema.Sandbox{}).Error; err != nil || !ds.fg.Has(name) {
		t.Fatal("project recovery point was deleted on restart")
	}
}

func TestSandboxACPConnection(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ev"), Status: "running", Host: "127.0.0.1", ACPPort: 8765, Token: "test-password"}
	db.Create(row)
	if _, _, _, err := s.acpConnection(ctx, row.ID); err == nil {
		t.Fatal("stale persisted connection accepted")
	}
	ds.fg.SeedSession(row.Name, "127.0.0.1:48765")
	if host, port, token, err := s.acpConnection(ctx, row.ID); err != nil || host != "127.0.0.1" || port != 48765 || token != row.Token {
		t.Fatalf("live connection: %s:%d token-match=%t err=%v", host, port, token == row.Token, err)
	}
	// No cached host/port and the container is not running.
	dead := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-noconn"), Status: "stopped"}
	db.Create(dead)
	if _, _, err := s.acpHostPort(ctx, dead.ID); err == nil {
		t.Fatal("dead sandbox should error")
	}
	if _, _, err := s.acpHostPort(ctx, 999); err == nil {
		t.Fatal("missing sandbox should error")
	}
}

func TestSandboxAcpHostPortAttach(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// A row with no cached host/port but a running container -> acpHostPort
	// attaches to derive the port.
	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-attach"), Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	if host, port, err := s.acpHostPort(ctx, row.ID); err != nil || host == "" || port == 0 {
		t.Fatalf("attach: %s:%d err=%v", host, port, err)
	}
}

func TestFilterAgentPlatformMCPDropsDuplicates(t *testing.T) {
	specs := sandboxops.FilterAgentMCP(sandboxops.ResolveAgentMCP([]gateway.MCPServerSpec{
		{Name: "grasp-tool", URL: "${GRASP_ARTIFACT_URL}"},
		{Name: "duplicate", URL: "http://grasp/mcp/sessions/a"},
		{Name: "git", URL: "https://example.com/mcp/git"},
	}, map[string]string{"GRASP_ARTIFACT_URL": "http://art"}))
	if len(specs) != 1 || specs[0].Name != "git" {
		t.Fatalf("specs=%+v", specs)
	}
}

func TestResolveAgentMCPSubstitutesMergedEnv(t *testing.T) {
	base := map[string]string{
		"GRASP_ARTIFACT_URL":   "http://art",
		"GRASP_ARTIFACT_TOKEN": "tok",
	}
	vars := runtime.MergeEnvIntoTemplateVars(base, map[string]string{
		"LOG_CENTER_TOKEN":     "secret-from-shared",
		"GRASP_ARTIFACT_TOKEN": "evil",
	})
	specs := sandboxops.ResolveAgentMCP([]gateway.MCPServerSpec{
		{Name: "server-log", URL: "https://logs.example/mcp", Headers: map[string]string{"Authorization": "Bearer ${LOG_CENTER_TOKEN}"}},
		{Name: "grasp-tool", URL: "${GRASP_ARTIFACT_URL}", Headers: map[string]string{"Authorization": "Bearer ${GRASP_ARTIFACT_TOKEN}"}},
	}, vars)
	if len(specs) != 2 {
		t.Fatalf("specs=%d", len(specs))
	}
	byName := map[string]gateway.MCPServerSpec{}
	for _, sp := range specs {
		byName[sp.Name] = sp
	}
	if got := byName["server-log"].Headers["Authorization"]; got != "Bearer secret-from-shared" {
		t.Fatalf("server-log Authorization=%q", got)
	}
	if got := byName["grasp-tool"].Headers["Authorization"]; got != "Bearer tok" {
		t.Fatalf("grasp-tool Authorization=%q", got)
	}
}

func TestSandboxServiceSetters(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{})
	svc.SetIdleTTL(3 * time.Minute)
	if svc.IdleTTL() != 3*time.Minute {
		t.Fatalf("ttl: %v", svc.IdleTTL())
	}
	svc.SetMaxSandboxes(5)
	if svc.MaxSandboxes() != 5 {
		t.Fatalf("max: %d", svc.MaxSandboxes())
	}
}

func residentRecord(row *sandboxschema.Sandbox) *sandboxrecord.Resident {
	return (*sandboxrecord.Resident)(row)
}
