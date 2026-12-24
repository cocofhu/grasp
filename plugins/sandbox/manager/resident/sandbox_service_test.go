package resident

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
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
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{Executor: fg.Commands.Run, InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace", InjectStore: gateway.NewBundleStore(), InjectAdvertise: func() string { return "http://control.example" }})
	skillsRoot := t.TempDir()
	skills := agentcatalogtest.New(skillsRoot)
	// Create an agent so sandbox starts can resolve a profile.
	if err := skills.Save(agentapi.Agent{Name: "agentA", AcpBackend: clicatalog.BackendCursor, ModelBinding: sandboxTestModelBinding(), Files: []agentapi.AgentFile{{Path: "rules/a.md", Content: "# a"}}}); err != nil {
		t.Fatal(err)
	}
	ds.host = mcptest.NewHost(artifacttest.New(t, db, 0).API())
	s := NewSandboxService(sandboxtest.ResidentStores(db), mgr, skills, ds.host, SandboxOptions{
		MCPEndpoint:  func() string { return "http://mcp.local" },
		IdleTTL:      time.Minute,
		Max:          2,
		ModelBinding: sandboxTestModelResolver,
	}, ledgertest.Writer(db))
	s.conversationBridgeReady = bridgeAlwaysReady
	return s
}

func installRecoveryStorage(t *testing.T, s *SandboxService, fg *sandboxtest.FakeGateway) {
	t.Helper()
	store, err := objectstore.NewLocal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	s.SetBackupStore(store)
	fg.Commands.Set((&workspaceExec{archive: "archive"}).run)
}

// bridgeAlwaysReady stands in for a resumed guest whose bridge already serves.
func bridgeAlwaysReady(context.Context, *gateway.Sandbox) error { return nil }

func TestSandboxServiceDefaults(t *testing.T) {
	db := newTestDB(t)
	fg := sandboxtest.New(t)
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	skills := agentcatalogtest.New(t.TempDir())
	host := mcptest.NewHost(artifacttest.New(t, db, 0).API())
	// Zero options -> defaults filled in.
	s := NewSandboxService(sandboxtest.ResidentStores(db), mgr, skills, host, SandboxOptions{}, ledgertest.Writer(db))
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

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-t1"), ProjectID: "grasp-sb-t1", ProjectOwner: "bob", Token: "fixture-private-password", Status: "running", SupportsACP: true, SupportsIDE: true}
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
	list, err := s.ListOwned(ctx, "bob")
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].ContainerStatus != "running" {
		t.Fatalf("list containerStatus = %q, want running", list[0].ContainerStatus)
	}
	for _, value := range []any{gv.PublicView(), list[0]} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{row.Token, "10.0.0.1", `"endpoints"`, `"password"`, `"token"`} {
			if strings.Contains(string(encoded), forbidden) {
				t.Fatalf("sandbox response exposes private connection data: %s", encoded)
			}
		}
	}
}

func TestSandboxGetViewStatusUnavailable(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ep-fail"), ProjectID: "grasp-sb-ep-fail", ProjectOwner: "bob", Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	ds.fg.FailGet = true

	gv, err := s.GetView(ctx, row.ID)
	if err != nil {
		t.Fatalf("GetView should succeed when gateway Get fails: %v", err)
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

	running := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-run"), ProjectID: "grasp-sb-run", ProjectOwner: "bob", Status: "running"}
	exited := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ex"), ProjectID: "grasp-sb-ex", ProjectOwner: "bob", Status: "stopped"}
	missing := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-gone"), ProjectID: "grasp-sb-gone", ProjectOwner: "bob", Status: "running"}
	db.Create(running)
	db.Create(exited)
	db.Create(missing)
	ds.setStatus(running.Name, "running")
	ds.setStatus(exited.Name, "exited")
	// missing: no setStatus → not in map → not_found

	before := ds.fg.ListCalls
	list, err := s.ListOwned(ctx, "bob")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if ds.fg.ListCalls-before != 1 {
		t.Fatalf("ListOwned should trigger exactly one gateway list, got %d", ds.fg.ListCalls-before)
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

	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-a"), ProjectID: "grasp-sb-a", ProjectOwner: "bob", Status: "running"})
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-b"), ProjectID: "grasp-sb-b", ProjectOwner: "bob", Status: "running"})

	list, err := s.ListOwned(ctx, "bob")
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
		db.Create(&sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "bob", Status: "running"})
		ds.setStatus(name, "running")
	}

	before := ds.fg.ListCalls
	start := time.Now()
	list, err := s.ListOwned(ctx, "bob")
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
	t.Logf("ListOwned(%d) took %v with %d gateway list call(s)", n, elapsed, ds.fg.ListCalls-before)
}

func TestSandboxStopDestroyCleanup(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	installRecoveryStorage(t, s, ds.fg)
	ctx := context.Background()

	r1 := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-a"), ProjectID: "grasp-sb-a", ProjectOwner: "bob", Status: "running"}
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

	r2 := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-b"), ProjectID: "grasp-sb-b", ProjectOwner: "bob", Status: "running"}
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

	// CleanupIdle saves only the running project, ignoring other owners' projects.
	projectID := "bulk"
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-c"), ProjectID: projectID, ProjectOwner: "alice", Status: "running"})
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
	installRecoveryStorage(t, s, ds.fg)
	ctx := context.Background()

	past := time.Now().Add(-time.Hour)
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-old"), ProjectID: "grasp-sb-old", ProjectOwner: "bob", Status: "running", LastActiveAt: &past})
	ds.setStatus("grasp-sb-old", "running")
	db.Create(&sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-keep"), ProjectID: "grasp-sb-keep", ProjectOwner: "bob", Status: "running"})
	s.idleSweep.Sweep(ctx)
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
	row := sandboxschema.Sandbox{Name: name, ProjectID: "saved-project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusStopped}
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

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-ev"), ProjectID: "grasp-sb-ev", ProjectOwner: "bob", Status: "running", SupportsACP: true, Token: "test-password"}
	db.Create(row)
	if _, _, _, err := s.acpConnection(ctx, row.ID); err == nil {
		t.Fatal("connection accepted without a gateway allocation")
	}
	ds.fg.SeedSession(row.Name, "127.0.0.1:48765")
	if host, port, token, err := s.acpConnection(ctx, row.ID); err != nil || host != "127.0.0.1" || port != 48765 || token != row.Token {
		t.Fatalf("live connection: %s:%d token-match=%t err=%v", host, port, token == row.Token, err)
	}
	// Stopped and missing allocations have no live session.
	dead := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-noconn"), ProjectID: "grasp-sb-noconn", ProjectOwner: "bob", Status: "stopped"}
	db.Create(dead)
	if _, _, _, err := s.acpConnection(ctx, dead.ID); err == nil {
		t.Fatal("dead sandbox should error")
	}
	if _, _, _, err := s.acpConnection(ctx, 999); err == nil {
		t.Fatal("missing sandbox should error")
	}
}

func TestSandboxACPUsesLiveSession(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &sandboxschema.Sandbox{Name: sandboxtest.LocalID("grasp-sb-attach"), ProjectID: "grasp-sb-attach", ProjectOwner: "bob", Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	if host, port, _, err := s.acpConnection(ctx, row.ID); err != nil || host == "" || port == 0 {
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

type observedIdlePolicy struct {
	installationapi.CapacityPolicy
	reads int
}

func (p *observedIdlePolicy) IdleTTL(ctx context.Context, fallback time.Duration) (time.Duration, error) {
	p.reads++
	return p.CapacityPolicy.IdleTTL(ctx, fallback)
}

func TestSandboxListSelectsOwnedRowsBeforeObservation(t *testing.T) {
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{failPs: true})
	rows := []sandboxschema.Sandbox{
		{Name: "one", ProjectID: "p1", ProjectOwner: "alice", Status: "running", RecoveryKind: sandboxstate.SandboxRecoveryKindSnapshot},
		{Name: "two", ProjectID: "p2", ProjectOwner: "alice", Status: "running", RecoveryKind: sandboxstate.SandboxRecoveryKindSnapshot},
		{Name: "other", ProjectID: "p3", ProjectOwner: "bob", Status: "running"},
		{Name: "unbound", ProjectOwner: "alice", Status: "running"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if live, err := sandboxrecords.NewRecords(db).RunningResidents(); err != nil || len(live) != 3 {
		t.Fatalf("expected bound residents across owners during recovery: %d, %v", len(live), err)
	}
	var reads []int64
	const callback = "test:count_selected_residents"
	if err := db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "sandboxes" {
			reads = append(reads, tx.RowsAffected)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(callback) })
	policy := &observedIdlePolicy{CapacityPolicy: s.policy}
	s.policy = policy
	var evaluated []uint
	s.SetConversationBusyLookup(func(id uint) bool {
		evaluated = append(evaluated, id)
		return false
	})
	if empty, err := s.ListOwned(t.Context(), ""); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty principal: %+v, %v", empty, err)
	}
	views, err := s.ListOwned(t.Context(), "alice")
	if err != nil || len(views) != 2 || len(reads) != 1 || reads[0] != 2 || len(evaluated) != 2 || policy.reads != 1 {
		t.Fatalf("views=%+v, query sizes=%v, evaluations=%v, policy reads=%d, err=%v", views, reads, evaluated, policy.reads, err)
	}
	for i, v := range views {
		if v.ID != evaluated[i] || v.ProjectOwner != "alice" || v.ProjectID == "" || v.ContainerStatus != "unknown" || v.DestroyAt == nil {
			t.Errorf("unexpected view under gateway outage: %+v", v)
		}
	}
	reads = nil
	s.SetConversationBusyLookup(func(uint) bool { return true })
	if result, err := s.CleanupIdle(t.Context(), "alice"); err != nil || result.Skipped != 2 || len(reads) != 3 || reads[0] != 2 {
		t.Fatalf("cleanup scope: result=%+v reads=%v err=%v", result, reads, err)
	}
	for _, id := range []uint{rows[2].ID, rows[3].ID} {
		if record, err := s.ConnectionRecord(t.Context(), id, "alice"); err == nil || record != nil {
			t.Fatalf("connection returned for inaccessible sandbox %d", id)
		}
	}
}
