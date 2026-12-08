package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/artifact"

	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/project"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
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
	mgr := sandbox.NewManager(fg.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skillsRoot := t.TempDir()
	skills := agentcatalogtest.New(skillsRoot)
	// Create an agent so sandbox starts can resolve a profile.
	if err := skills.Save(agentapi.Agent{Name: "agentA", AcpBackend: modelrouting.BackendCursor, ModelBinding: sandboxTestModelBinding(), Files: []agentapi.AgentFile{{Path: "rules/a.md", Content: "# a"}}}); err != nil {
		t.Fatal(err)
	}
	ds.host = mcp.NewHost(artifact.NewLegacyService(db))
	s := NewSandboxService(db, mgr, skills, ds.host, SandboxOptions{
		ProfilesRoot: skillsRoot,
		MCPEndpoint:  "http://mcp.local",
		IdleTTL:      time.Minute,
		Max:          2,
		ModelBinding: sandboxTestModelResolver,
	}, ledgertest.Writer(db))
	s.soloBridgeReady = bridgeAlwaysReady
	return s
}

// startSoloSandbox starts agentA's resident sandbox without a Solo session.
func startSoloSandbox(t *testing.T, s *SandboxService) *models.Sandbox {
	t.Helper()
	agent, _ := s.skills.Get("agentA")
	row := &models.Sandbox{Name: "solo-agentA", Profile: agent.Name, Purpose: models.SandboxPurposeSolo, ThreadID: "solo-thread", Status: "creating", Token: "test-password"}
	if err := s.db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	s.startAgentContainer(row.ID, row.Name, agent.Name, row.ThreadID, "solo-run", row.Token, nil, s.effectiveAgent(agent), agentContainerExtra{Resident: true})
	if err := s.db.First(row, row.ID).Error; err != nil || row.Status != "running" {
		t.Fatalf("sandbox did not start: %v %s", err, row.Error)
	}
	t.Cleanup(func() { _ = s.Destroy(context.Background(), row.ID) })
	return row
}

func installRecoveryStorage(t *testing.T, s *SandboxService) {
	t.Helper()
	store, err := solobackup.NewLocal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	s.SetBackupStore(store)
	(&workspaceExec{archive: "archive"}).install(t)
}

// bridgeAlwaysReady stands in for a resumed guest whose bridge already serves.
func bridgeAlwaysReady(context.Context, *sandbox.Sandbox) error { return nil }

func sandboxTestModelBinding() *modelrouting.Binding {
	return &modelrouting.Binding{Kind: "configuration", ConfigurationID: "sandbox-fixture"}
}

func sandboxTestAppliedBindings(t *testing.T, s *SandboxService, row *models.Sandbox) {
	t.Helper()
	agent, ok := s.skills.Get(row.Profile)
	if !ok {
		t.Fatal("missing fixture Agent")
	}
	model, git, err := s.currentBindingFingerprints(s.effectiveAgent(agent), row.Repos)
	if err != nil {
		t.Fatal(err)
	}
	row.ModelBindingFingerprint, row.GitBindingsFingerprint = model, git
}

func sandboxTestModelResolver(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
	if binding == nil || binding.Kind != "configuration" || binding.ConfigurationID == "" {
		return modelrouting.Resolved{}, fmt.Errorf("model configuration is required")
	}
	resolved := modelrouting.Resolved{Backend: modelrouting.Backend(backend), CredentialID: "fixture-key", Secret: "test-key", Binding: modelrouting.Binding{Kind: "platform", ModelID: "fixture-model"}}
	if backend == "opencode" || backend == "codex" || backend == "deepseek_harness" {
		protocol := modelrouting.ProtocolChat
		if backend == "codex" {
			protocol = modelrouting.ProtocolResponses
		} else if backend == "deepseek_harness" {
			protocol = modelrouting.ProtocolAnthropic
		}
		resolved.Binding.Kind = "connection"
		resolved.Connection = &modelrouting.Connection{ID: "fixture-connection", ProviderID: "custom", Protocol: protocol, BaseURL: "https://models.example/v1", Auth: modelrouting.Auth{Scheme: "bearer"}, Models: []modelrouting.Model{{ID: "fixture-model", Source: "manual"}}}
	}
	return resolved, nil
}

func TestSandboxServiceDefaults(t *testing.T) {
	db := newTestDB(t)
	fg := sandboxtest.New(t)
	mgr := sandbox.NewManager(fg.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID})
	skills := agentcatalogtest.New(t.TempDir())
	host := mcp.NewHost(artifact.NewLegacyService(db))
	// Zero options -> defaults filled in.
	s := NewSandboxService(db, mgr, skills, host, SandboxOptions{}, ledgertest.Writer(db))
	if s.IdleTTL() <= 0 || s.MaxSandboxes() <= 0 {
		t.Fatalf("defaults not applied: %+v", s)
	}
}

func TestRunSandboxLifecycle(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// Empty name is a no-op for all three.
	s.RegisterRunRegistration(runtimeInfo(""))
	s.RetireRunSandbox("")
	s.UnregisterRunSandbox("")

	name := "grasp-sb-run1"
	ds.setStatus(name, "running")
	s.RegisterRunRegistration(runtimeInfo(name))

	// Row created, active (busy) in view.
	var row models.Sandbox
	if err := db.Where("name = ?", name).First(&row).Error; err != nil {
		t.Fatalf("register row: %v", err)
	}
	if row.Purpose != "run" || row.Status != "running" {
		t.Fatalf("row: %+v", row)
	}
	v := s.view(ctx, residentRecord(&row))
	if !v.Busy {
		t.Fatal("run sandbox should be busy while active")
	}
	if !s.isBusyRow(residentRecord(&row)) {
		t.Fatal("isBusyRow should be true")
	}

	// Retire clears active flag; the deadline shows once the sweeper knows the
	// environment is idle-reclaimable (E2B).
	s.RetireRunSandbox(name)
	db.Where("name = ?", name).First(&row)
	if row.LastActiveAt == nil || s.view(ctx, residentRecord(&row)).DestroyAt != nil {
		t.Fatal("retire should start the idle interval without guessing a deadline")
	}
	ds.fg.Driver = "e2b"
	s.sweepOnce(ctx)
	db.Where("name = ?", name).First(&row)
	if row.Status != "running" || s.view(ctx, residentRecord(&row)).DestroyAt == nil {
		t.Fatal("retired E2B sandbox should show the common idle deadline")
	}
	if s.isBusyRow(residentRecord(&row)) {
		t.Fatal("retired sandbox no longer active")
	}

	// Unregister deletes the row.
	s.UnregisterRunSandbox(name)
	if err := db.Where("name = ?", name).First(&models.Sandbox{}).Error; err != gorm.ErrRecordNotFound {
		t.Fatalf("row should be deleted, got %v", err)
	}
}

func TestRegisterRunSandboxStampsVisitReady(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	info := runtimeInfo("grasp-sb-ready")
	old := models.StateRun{RunID: info.RunID, NodeID: info.NodeID, Iteration: 1, Status: "completed"}
	cur := models.StateRun{RunID: info.RunID, NodeID: info.NodeID, Iteration: 2, Status: "running"}
	db.Create(&old)
	db.Create(&cur)

	s.RegisterRunRegistration(info)
	db.First(&cur, cur.ID)
	db.First(&old, old.ID)
	if cur.SandboxReadyAt == nil || old.SandboxReadyAt != nil {
		t.Fatalf("ready stamp: active=%v finished=%v", cur.SandboxReadyAt, old.SandboxReadyAt)
	}
	first := *cur.SandboxReadyAt

	// A later rebuild of the same visit's sandbox keeps the first boot.
	time.Sleep(5 * time.Millisecond)
	again := info
	again.Name = "grasp-sb-ready-2"
	s.RegisterRunRegistration(again)
	db.First(&cur, cur.ID)
	if !cur.SandboxReadyAt.Equal(first) {
		t.Fatalf("ready moved: %v → %v", first, cur.SandboxReadyAt)
	}
}

func runtimeInfo(name string) runtime.RunSandboxInfo {
	return runtime.RunSandboxInfo{
		Name: name, Profile: "agentA", RunID: "run-" + name, NodeID: "impl",
		Host: "127.0.0.1", ACPPort: 8765,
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

	row := &models.Sandbox{Name: "grasp-sb-t1", Purpose: models.SandboxPurposeSolo, Status: "running", ACPPort: 1, CodeServerPort: 2}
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

	row := &models.Sandbox{Name: "grasp-sb-ep-fail", Purpose: models.SandboxPurposeSolo, Status: "running"}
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
	if gv.ContainerStatus != "running" {
		t.Fatalf("containerStatus = %q, want running", gv.ContainerStatus)
	}
}

func TestSandboxListBatchStatuses(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	running := &models.Sandbox{Name: "grasp-sb-run", Purpose: models.SandboxPurposeSolo, Status: "running"}
	exited := &models.Sandbox{Name: "grasp-sb-ex", Purpose: models.SandboxPurposeSolo, Status: "stopped"}
	missing := &models.Sandbox{Name: "grasp-sb-gone", Purpose: models.SandboxPurposeSolo, Status: "running"}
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

	db.Create(&models.Sandbox{Name: "grasp-sb-a", Purpose: models.SandboxPurposeSolo, Status: "running"})
	db.Create(&models.Sandbox{Name: "grasp-sb-b", Purpose: models.SandboxPurposeSolo, Status: "running"})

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
		db.Create(&models.Sandbox{Name: name, Purpose: models.SandboxPurposeSolo, Status: "running"})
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

	r1 := &models.Sandbox{Name: "grasp-sb-a", Purpose: models.SandboxPurposeSolo, Status: "running"}
	db.Create(r1)
	ds.setStatus(r1.Name, "running")
	if err := s.Stop(ctx, r1.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	var got models.Sandbox
	db.First(&got, r1.ID)
	if got.Status != "stopped" {
		t.Fatalf("stopped status = %s", got.Status)
	}

	r2 := &models.Sandbox{Name: "grasp-sb-b", Purpose: models.SandboxPurposeSolo, Status: "running", RunID: "rr"}
	db.Create(r2)
	if err := s.Destroy(ctx, r2.ID); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if err := db.First(&models.Sandbox{}, r2.ID).Error; err != gorm.ErrRecordNotFound {
		t.Fatal("destroyed row should be gone")
	}
	if e := s.Stop(ctx, 999); e == nil {
		t.Fatal("stop missing should error")
	}
	if e := s.Destroy(ctx, 999); e == nil {
		t.Fatal("destroy missing should error")
	}

	// CleanupIdle destroys remaining non-busy sandboxes.
	db.Create(&models.Sandbox{Name: "grasp-sb-c", Purpose: models.SandboxPurposeSolo, Status: "running"})
	ds.setStatus("grasp-sb-c", "running")
	destroyed, _ := s.CleanupIdle(ctx)
	if destroyed < 1 {
		t.Fatalf("cleanup destroyed=%d", destroyed)
	}
}

// Workflow run namespaces belong to the engine: destroying any of the run's
// sandboxes — mid-run or after it finished — never touches the host's state
// for that run, so the node executing elsewhere keeps its MCP session.
func TestDestroyRunSandboxLeavesWorkflowMCPToEngine(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	if err := db.Create(&models.Run{ID: "run-live", Status: "running"}).Error; err != nil {
		t.Fatal(err)
	}
	ds.host.SetActiveNode("run-live", "test", &models.AgentCapabilities{Interaction: models.InteractionAuto}, "")
	upstream := &models.Sandbox{Name: "grasp-sb-impl", Purpose: "run", Status: "running", RunID: "run-live"}
	current := &models.Sandbox{Name: "grasp-sb-test", Purpose: "run", Status: "running", RunID: "run-live"}
	db.Create(upstream)
	db.Create(current)

	if err := s.Destroy(ctx, upstream.ID); err != nil {
		t.Fatalf("destroy upstream: %v", err)
	}
	db.Model(&models.Run{}).Where("id = ?", "run-live").Update("status", "completed")
	if err := s.Destroy(ctx, current.ID); err != nil {
		t.Fatalf("destroy current: %v", err)
	}
	if got := ds.host.ActiveNode("run-live"); got != "test" {
		t.Fatalf("sandbox teardown released the workflow run's MCP state: active=%q", got)
	}
}

// Solo sandboxes own their namespace: the row's token authorizes while the
// session uses it, and destroying it ends and releases the scope.
func TestSandboxScopesFollowSandboxRow(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	runRow := &models.Sandbox{Name: "grasp-sb-r", Purpose: "run", Status: "running", RunID: "run-a", Token: "tok-run"}
	soloRow := &models.Sandbox{Name: "grasp-sb-s", Purpose: models.SandboxPurposeSolo, Status: "running", RunID: "solo-a", Token: "tok-solo", Profile: "agentA", ThreadID: "sess"}
	db.Create(runRow)
	db.Create(soloRow)
	session := models.SoloSession{ID: "sess", AgentName: "agentA", SandboxID: soloRow.ID, Status: models.SoloStatusStarting}
	db.Create(&session)

	if ds.host.AuthorizeRun("run-a", "tok-run") {
		t.Fatal("a workflow sandbox row authorized its own namespace")
	}
	if ds.host.AuthorizeRun("solo-a", "tok-run") {
		t.Fatal("another namespace's token authorized")
	}
	for _, status := range []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning, models.SoloStatusStopping} {
		db.Model(&session).Update("status", status)
		if !ds.host.AuthorizeRun("solo-a", "tok-solo") {
			t.Fatalf("Solo session %s must authorize", status)
		}
	}
	db.Model(&session).Update("status", models.SoloStatusClosed)
	if ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("closed Solo session still authorized")
	}
	db.Model(&session).Updates(map[string]any{"status": models.SoloStatusRunning, "sandbox_id": soloRow.ID + 100})
	if ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("replaced Solo sandbox still authorized")
	}
	db.Model(&session).Update("sandbox_id", soloRow.ID)
	db.Model(soloRow).Update("profile", "missing-agent")
	db.Model(&session).Update("agent_name", "missing-agent")
	if ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("Solo sandbox without its Agent still authorized")
	}

	db.Model(soloRow).Update("profile", "agentA")
	db.Model(&session).Update("agent_name", "agentA")
	db.Model(soloRow).Update("status", "error")
	if ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("errored Solo sandbox still authorized")
	}
	db.Model(soloRow).Update("status", "running")
	if !ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("restored Solo sandbox must authorize")
	}
	ds.host.SetActiveNode("solo-a", "agent", nil, "")
	if err := s.Destroy(ctx, soloRow.ID); err != nil {
		t.Fatal(err)
	}
	if ds.host.AuthorizeRun("solo-a", "tok-solo") {
		t.Fatal("destroyed Solo sandbox still authorized")
	}
	if got := ds.host.ActiveNode("solo-a"); got != "mcp" {
		t.Fatalf("destroying a Solo sandbox must release its MCP state: active=%q", got)
	}
}

func TestSandboxBusyGuards(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	name := "grasp-sb-busy"
	s.RegisterRunRegistration(runtimeInfo(name)) // marks runActive
	var row models.Sandbox
	db.Where("name = ?", name).First(&row)
	if e := s.Stop(ctx, row.ID); e == nil {
		t.Fatal("stop busy should error")
	}
	if e := s.Destroy(ctx, row.ID); e == nil {
		t.Fatal("destroy busy should error")
	}
}

func TestSandboxSweeper(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	installRecoveryStorage(t, s)
	ctx := context.Background()

	past := time.Now().Add(-time.Hour)
	db.Create(&models.Sandbox{Name: "grasp-sb-old", Purpose: models.SandboxPurposeSolo, Status: "running", LastActiveAt: &past})
	ds.setStatus("grasp-sb-old", "running")
	db.Create(&models.Sandbox{Name: "grasp-sb-keep", Purpose: models.SandboxPurposeSolo, Status: "running"})
	s.sweepOnce(ctx)
	var n int64
	db.Model(&models.Sandbox{}).Count(&n)
	if n != 2 {
		t.Fatalf("sweeper removed durable recovery row: %d", n)
	}
	var kept models.Sandbox
	db.Where("name = ?", "grasp-sb-old").First(&kept)
	if kept.Status != "running" || len(kept.RecoveryPoints) != 0 {
		t.Fatalf("idle Docker sandbox was reclaimed: %+v", kept)
	}

	// RunSweeper respects context cancellation.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	s.RunSweeper(cctx) // returns immediately
}

func TestSandboxReconcileOnStartup(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// run-purpose rows: a gone one is dropped; a live one is kept and retired
	// with a deadline; an adopted one is kept in use with no deadline.
	db.Create(&models.Sandbox{Name: "grasp-sb-run", Purpose: "run", Status: "running", RunID: "rid"})
	db.Create(&models.Sandbox{Name: "grasp-sb-run-live", Purpose: "run", Status: "running", RunID: "rid3"})
	ds.setStatus("grasp-sb-run-live", "running")
	past := time.Now().Add(-time.Minute)
	db.Create(&models.Sandbox{Name: "grasp-sb-run-adopted", Purpose: "run", Status: "running", RunID: "rid4", DestroyAt: &past})
	ds.setStatus("grasp-sb-run-adopted", "running")
	// Rows no workflow run or Solo session owns are reclaimed, live or not.
	db.Create(&models.Sandbox{Name: "grasp-sb-unowned", Purpose: "retired", Status: "running"})
	ds.setStatus("grasp-sb-unowned", "running")
	db.Create(&models.Sandbox{Name: "grasp-sb-unowned-stopped", Purpose: "retired", Status: "stopped"})
	ds.setStatus("grasp-sb-unowned-stopped", "stopped")
	// orphan sandbox present on the gateway but with no DB row.
	ds.setStatus("grasp-sb-orphan", "running")

	s.ReconcileOnStartup(ctx, map[string]bool{"grasp-sb-run-adopted": true})

	var runLive, adopted models.Sandbox
	ds.fg.Driver = "e2b"
	if err := db.Where("name = ?", "grasp-sb-run-live").First(&runLive).Error; err == nil {
		s.idleReclaimExempt(ctx, residentRecord(&runLive))
	}
	if err := db.Where("name = ?", "grasp-sb-run-live").First(&runLive).Error; err != nil || runLive.ModelActiveAt != nil || s.view(ctx, residentRecord(&runLive)).DestroyAt == nil {
		t.Fatalf("live run row should keep its idle interval and deadline: err=%v row=%+v", err, runLive)
	}
	if err := db.Where("name = ?", "grasp-sb-run-adopted").First(&adopted).Error; err != nil || adopted.DestroyAt != nil {
		t.Fatalf("adopted run row should be kept without deadline: err=%v destroyAt=%v", err, adopted.DestroyAt)
	}
	if !s.isBusyRow(residentRecord(&adopted)) {
		t.Fatal("adopted run sandbox should be marked in use")
	}
	if !ds.fg.Has("grasp-sb-run-live") || !ds.fg.Has("grasp-sb-run-adopted") {
		t.Fatal("live run gateway sandboxes must remain")
	}
	if err := db.Where("name = ?", "grasp-sb-run").First(&models.Sandbox{}).Error; err != nil {
		t.Fatal("unconfirmed missing run row should retain its binding")
	}
	for _, name := range []string{"grasp-sb-unowned", "grasp-sb-unowned-stopped"} {
		if err := db.Where("name = ?", name).First(&models.Sandbox{}).Error; err != gorm.ErrRecordNotFound || ds.fg.Has(name) {
			t.Fatalf("unowned sandbox %s was kept: %v", name, err)
		}
	}
	// g1.1/g1.2: recycled names are Destroy'd; g1.3: unmanaged orphans Destroy'd.
	if ds.fg.Has("grasp-sb-run") {
		t.Fatal("run gateway sandbox should be destroyed (g1.1)")
	}
	if ds.fg.Has("grasp-sb-orphan") {
		t.Fatal("orphan gateway sandbox should be destroyed (g1.3)")
	}
}

// Stopped recovery points survive startup reconciliation.
func TestSandboxReconcileRetainsStoppedRecovery(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	for _, purpose := range []models.SandboxPurpose{"run", models.SandboxPurposeSolo} {
		name := "gw-stopped-" + string(purpose)
		db.Create(&models.Sandbox{Name: name, Purpose: purpose, Status: "stopped"})
		ds.setStatus(name, "stopped")
	}
	s.ReconcileOnStartup(ctx, nil)

	for _, purpose := range []models.SandboxPurpose{"run", models.SandboxPurposeSolo} {
		name := "gw-stopped-" + string(purpose)
		if err := db.Where("name = ?", name).First(&models.Sandbox{}).Error; err != nil || !ds.fg.Has(name) {
			t.Fatalf("%s recovery point was deleted on restart", purpose)
		}
	}
}

func TestSandboxCancelAndTerminal(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// Cancel with no live connection is a no-op.
	s.Cancel(123)

	row := &models.Sandbox{Name: "grasp-sb-term", Purpose: models.SandboxPurposeSolo, Status: "stopped"}
	db.Create(row)
	// container not running -> terminal errors.
	if _, err := s.OpenTerminal(ctx, row.ID); err == nil {
		t.Fatal("terminal on stopped container should error")
	}
	if _, err := s.OpenTerminal(ctx, 999); err == nil {
		t.Fatal("terminal on missing should error")
	}
}

func TestSandboxViewForRunNode(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &models.Sandbox{Name: "grasp-sb-lookup", Purpose: "run", Status: "running", RunID: "runS", NodeID: "n1"}
	db.Create(row)
	ds.setStatus(row.Name, "running")

	v, err := s.SandboxViewForRunNode(ctx, "runS", "n1")
	if err != nil || v == nil || v.ID != row.ID || v.ContainerStatus != "running" {
		t.Fatalf("lookup: v=%+v err=%v", v, err)
	}

	ds.setStatus(row.Name, "exited")
	if _, err := s.SandboxViewForRunNode(ctx, "runS", "n1"); !errors.Is(err, ErrSandboxAbsent) {
		t.Fatalf("non-running container should be absent: %v", err)
	}
	if _, err := s.SandboxViewForRunNode(ctx, "no-run", "n1"); !errors.Is(err, ErrSandboxAbsent) {
		t.Fatalf("missing record should be absent: %v", err)
	}
}

func TestSandboxLogFallback(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &models.Sandbox{Name: "grasp-sb-log", Purpose: "run", Status: "exited", RunID: "runL", NodeID: "n1"}
	db.Create(row)
	ds.setStatus(row.Name, "exited") // not running -> use archived fallback
	db.Create(&models.SandboxLog{Name: row.Name, RunID: "runL", NodeID: "n1", Content: "archived output"})

	content, live, err := s.NodeSandboxLog(ctx, "runL", "n1")
	if err != nil || live || content != "archived output" {
		t.Fatalf("nodelog: %q live=%v err=%v", content, live, err)
	}
	byID, live2, err := s.SandboxLogByID(ctx, row.ID)
	if err != nil || live2 || byID != "archived output" {
		t.Fatalf("logbyid: %q live=%v err=%v", byID, live2, err)
	}
	// Missing archive -> not found.
	if _, _, err := s.NodeSandboxLog(ctx, "no-run", ""); err == nil {
		t.Fatal("missing node log should error")
	}
	if _, _, err := s.SandboxLogByID(ctx, 999); err == nil {
		t.Fatal("missing sandbox log by id should error")
	}
}

func TestSandboxACPConnection(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &models.Sandbox{Name: "grasp-sb-ev", Purpose: models.SandboxPurposeSolo, Status: "running", Host: "127.0.0.1", ACPPort: 8765, Token: "test-password"}
	db.Create(row)
	if host, port, token, err := s.acpConnection(ctx, row.ID); err != nil || host != "127.0.0.1" || port != 8765 || token != row.Token {
		t.Fatalf("persisted connection: %s:%d token-match=%t err=%v", host, port, token == row.Token, err)
	}
	// No cached host/port and the container is not running.
	dead := &models.Sandbox{Name: "grasp-sb-noconn", Purpose: models.SandboxPurposeSolo, Status: "stopped"}
	db.Create(dead)
	if _, _, err := s.acpHostPort(ctx, dead.ID); err == nil {
		t.Fatal("dead sandbox should error")
	}
	if _, _, err := s.acpHostPort(ctx, 999); err == nil {
		t.Fatal("missing sandbox should error")
	}
}

// Running sandboxes prefer live gateway logs (including successful empty reads).
func TestSandboxLogByIDLive(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := &models.Sandbox{Name: "grasp-sb-livelog", Purpose: models.SandboxPurposeSolo, Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	ds.fg.SetLogs(row.Name, "live body")
	db.Create(&models.SandboxLog{Name: row.Name, Content: "archived body"})
	content, live, err := s.SandboxLogByID(ctx, row.ID)
	if err != nil || !live || content != "live body" {
		t.Fatalf("log: %q live=%v err=%v (want live body, live=true)", content, live, err)
	}

	// Live empty read must surface as found/live, not fall through to archive.
	empty := &models.Sandbox{Name: "grasp-sb-liveempty", Purpose: models.SandboxPurposeSolo, Status: "running"}
	db.Create(empty)
	ds.setStatus(empty.Name, "running")
	ds.fg.SetLogs(empty.Name, "")
	db.Create(&models.SandboxLog{Name: empty.Name, Content: "archived empty-fallback"})
	cEmpty, liveEmpty, err := s.SandboxLogByID(ctx, empty.ID)
	if err != nil || !liveEmpty || cEmpty != "" {
		t.Fatalf("live empty: %q live=%v err=%v", cEmpty, liveEmpty, err)
	}

	run := &models.Sandbox{Name: "grasp-sb-runlive", Purpose: "run", Status: "running", RunID: "rl", NodeID: "n"}
	db.Create(run)
	ds.setStatus(run.Name, "running")
	ds.fg.SetLogs(run.Name, "live run body")
	db.Create(&models.SandboxLog{Name: run.Name, RunID: "rl", NodeID: "n", Content: "archived run body"})
	c2, live2, err := s.NodeSandboxLog(ctx, "rl", "n")
	if err != nil || !live2 || c2 != "live run body" {
		t.Fatalf("node log: %q live=%v err=%v (want live, live=true)", c2, live2, err)
	}

	// Live read failure must propagate (not disguise as no-source / archive).
	fail := &models.Sandbox{Name: "grasp-sb-livefail", Purpose: "run", Status: "running", RunID: "rf", NodeID: "n"}
	db.Create(fail)
	ds.setStatus(fail.Name, "running")
	ds.fg.FailLogs = true
	if _, _, err := s.NodeSandboxLog(ctx, "rf", "n"); err == nil {
		t.Fatal("live logs failure should error")
	}
	ds.fg.FailLogs = false
}

func TestFirstRepoURL(t *testing.T) {
	if firstRepoURL(nil) != "" {
		t.Fatal("nil repos")
	}
	if firstRepoURL([]models.SessionRepo{}) != "" {
		t.Fatal("empty repos")
	}
	if got := firstRepoURL([]models.SessionRepo{{RepoURL: "https://a.git"}, {RepoURL: "https://b.git"}}); got != "https://a.git" {
		t.Fatalf("first = %q", got)
	}
}

func TestSandboxCleanupAndSweepBusySkip(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	installRecoveryStorage(t, s)
	ctx := context.Background()

	// A busy run sandbox is skipped by CleanupIdle; an idle test row is destroyed.
	busyName := "grasp-sb-busy2"
	s.RegisterRunRegistration(runtimeInfo(busyName)) // marks runActive (busy)
	db.Create(&models.Sandbox{Name: "grasp-sb-idle", Purpose: models.SandboxPurposeSolo, Status: "running"})
	ds.setStatus("grasp-sb-idle", "running")
	destroyed, skipped := s.CleanupIdle(ctx)
	if destroyed < 1 || skipped < 1 {
		t.Fatalf("cleanup destroyed=%d skipped=%d (want >=1 each)", destroyed, skipped)
	}

	// sweepOnce skips a busy row even past its TTL deadline.
	past := time.Now().Add(-time.Hour)
	db.Model(&models.Sandbox{}).Where("name = ?", busyName).Update("last_active_at", &past)
	s.sweepOnce(ctx)
	var stillThere int64
	db.Model(&models.Sandbox{}).Where("name = ?", busyName).Count(&stillThere)
	if stillThere != 1 {
		t.Fatalf("busy row should survive sweep, count=%d", stillThere)
	}
}

func TestSandboxAcpHostPortAttach(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// A row with no cached host/port but a running container -> acpHostPort
	// attaches to derive the port.
	row := &models.Sandbox{Name: "grasp-sb-attach", Purpose: models.SandboxPurposeSolo, Status: "running"}
	db.Create(row)
	ds.setStatus(row.Name, "running")
	if host, port, err := s.acpHostPort(ctx, row.ID); err != nil || host == "" || port == 0 {
		t.Fatalf("attach: %s:%d err=%v", host, port, err)
	}
}

func TestWorkflowDeleteError(t *testing.T) {
	db := newTestDB(t)
	wf := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, workflowtest.NewRemoval(db).RemoveWorkflow)
	sqlDB, _ := db.DB()
	sqlDB.Close()
	if err := wf.Delete("x"); err == nil {
		t.Error("delete on closed db should error")
	}
}

func TestSandboxChatErrors(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	if _, _, err := s.ChatWithTimeout(ctx, 999, "hi", nil, 0, nil, nil); err == nil {
		t.Fatal("chat missing should error")
	}
	run := &models.Sandbox{Name: "grasp-sb-chat-run", Purpose: "run", Status: "running"}
	db.Create(run)
	ds.setStatus(run.Name, "running")
	if _, _, err := s.ensureConnected(ctx, run.ID); err == nil || !strings.Contains(err.Error(), "Solo") {
		t.Fatalf("workflow sandbox accepted a chat: %v", err)
	}
	row := &models.Sandbox{Name: "grasp-sb-chat", Profile: "agentA", Purpose: models.SandboxPurposeSolo, Status: "running"}
	sandboxTestAppliedBindings(t, s, row)
	db.Create(row)
	if _, _, err := s.ensureConnected(ctx, row.ID); err == nil {
		t.Fatal("chat on a missing container should error")
	}
}

// fakeACPServer starts an httptest server whose /ws endpoint speaks enough of
// the ACP protocol for Connect + ChatStream: it acks connect with a connected
// frame and answers each chat with one event + prompt_done.
func fakeACPServer(t *testing.T) (*httptest.Server, int) {
	return fakeACPServerWithConnectGate(t, nil)
}

func fakeACPServerWithConnectGate(t *testing.T, gate <-chan struct{}) (*httptest.Server, int) {
	t.Helper()
	return fakeACPServerGatedStream(t, nil, false, gate,
		map[string]any{
			"type": "session_update",
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": "text", "text": "hi"},
			},
		},
		map[string]any{"type": "prompt_done"},
	)
}

// fakeACPServerFrames sends the supplied event bodies for each chat, through
// the real ACP client's WebSocket and dispatch path.
func fakeACPServerFrames(t *testing.T, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	return fakeACPServerFramesOnChat(t, nil, frames...)
}

func fakeACPServerFramesOnChat(t *testing.T, onChat func([]byte), frames ...map[string]any) (*httptest.Server, int) {
	return fakeACPServerStream(t, onChat, false, frames...)
}

func fakeACPServerStream(t *testing.T, onChat func([]byte), closeAfterChat bool, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	return fakeACPServerGatedStream(t, onChat, closeAfterChat, nil, frames...)
}

func fakeACPServerGatedStream(t *testing.T, onChat func([]byte), closeAfterChat bool, gate <-chan struct{}, frames ...map[string]any) (*httptest.Server, int) {
	t.Helper()
	up := websocket.Upgrader{}
	mux := http.NewServeMux()
	// Mirror the real bridge's unified-auth login: hand out a session cookie so
	// the platform's WaitForACPReady / ACP client can authenticate before /ws.
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"next":"/"}`))
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		generation := 1
		for {
			_, msg, err := c.ReadMessage()
			if err != nil {
				return
			}
			var m struct {
				Op   string `json:"op"`
				OpID string `json:"opId"`
			}
			json.Unmarshal(msg, &m)
			switch m.Op {
			case "connect":
				if gate != nil {
					select {
					case <-gate:
					case <-r.Context().Done():
						return
					}
				}
				c.WriteJSON(map[string]any{"op": "connected", "sessionId": fmt.Sprintf("sess-%d", generation)})
			case "restart_agent":
				generation++
				c.WriteJSON(map[string]any{"op": "connected", "sessionId": fmt.Sprintf("sess-%d", generation)})
			case "chat":
				if onChat != nil {
					onChat(msg)
				}
				for _, frame := range frames {
					if err := c.WriteJSON(map[string]any{"op": "event", "opId": m.OpID, "data": frame}); err != nil {
						return
					}
				}
				if closeAfterChat {
					return
				}
			}
		}
	})
	srv := httptest.NewServer(mux)
	_, portStr, _ := strings.Cut(srv.Listener.Addr().String(), ":")
	port, _ := strconv.Atoi(portStr)
	return srv, port
}

func TestSoloSandboxStartChatAndDestroy(t *testing.T) {
	db := newTestDB(t)
	acp, port := fakeACPServer(t)
	defer acp.Close()
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	row := startSoloSandbox(t, s)
	var got strings.Builder
	if _, _, err := s.ChatWithTimeout(ctx, row.ID, "hello", nil, 0, nil, func(raw json.RawMessage) {
		got.Write(raw)
	}); err != nil {
		t.Fatalf("chat: %v", err)
	}
	if got.Len() == 0 {
		t.Fatal("expected streamed acp events")
	}

	// Cancel then teardown via Destroy exercises teardownLive.
	s.Cancel(row.ID)
	if err := s.Destroy(ctx, row.ID); err != nil {
		t.Fatalf("destroy: %v", err)
	}
}

func TestSoloSandboxStartUsesOnlySelectedModelConfiguration(t *testing.T) {
	db := newTestDB(t)
	acp, port := fakeACPServer(t)
	defer acp.Close()
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, db, ds)

	effective := agentapi.Agent{
		Name:         "agentA",
		AcpBackend:   "opencode",
		ModelBinding: sandboxTestModelBinding(),
		Env: map[string]string{
			"GRASP_OPENCODE_PROVIDER": "tencent-tokenhub",
			"ACP_BRIDGE_MODEL":        "deepseek/deepseek-flash",
		},
		Layout: agentapi.AgentLayout{
			ConfigRoot:   "/root/.config/opencode",
			WorkspaceDir: "/root/workspace",
		},
	}
	row := &models.Sandbox{Name: "grasp-sb-effective", Profile: "agentA", Purpose: models.SandboxPurposeSolo, ThreadID: "effective", Status: "creating", Token: "test-password"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "effective-run", row.Token, nil, effective, agentContainerExtra{Resident: true})
	if err := db.First(row, row.ID).Error; err != nil || row.Status != "running" {
		t.Fatalf("sandbox status=%s error=%s err=%v", row.Status, row.Error, err)
	}
	t.Cleanup(func() { _ = s.Destroy(context.Background(), row.ID) })
	env := ds.fg.LastCreateEnv()
	if got := env["ACP_BRIDGE_MODEL"]; got != "fixture-model" {
		t.Fatalf("ACP_BRIDGE_MODEL=%q", got)
	}
	if env["GRASP_OPENCODE_PROVIDER"] != "" || env[runtime.EnvModelConnection] == "" {
		t.Fatal("an environment model overrode the selected model configuration")
	}
}

func TestSandboxChatReconnect(t *testing.T) {
	db := newTestDB(t)
	acp, port := fakeACPServer(t)
	defer acp.Close()
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	// A running row with no in-memory live connection forces ensureConnected to
	// re-attach (Attach -> ACP Connect) lazily.
	name := "grasp-sb-reconn"
	ds.setStatus(name, "running")
	row := &models.Sandbox{Name: name, Profile: "agentA", Purpose: models.SandboxPurposeSolo, ThreadID: "english-reconnect", Status: "running", Token: "test-password"}
	sandboxTestAppliedBindings(t, s, row)
	db.Create(row)
	if err := db.Create(&models.SoloSession{ID: row.ThreadID, SandboxID: row.ID, AgentLanguage: "en"}).Error; err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ChatWithTimeout(ctx, row.ID, "hi", nil, 0, nil, func(json.RawMessage) {}); err != nil {
		t.Fatalf("chat reconnect: %v", err)
	}
	assertSoloEnglishClient(t, s.live[row.ID].acp)
	// A second chat reuses the now-live connection (IsConnected path).
	if _, _, err := s.ChatWithTimeout(ctx, row.ID, "again", nil, 0, nil, func(json.RawMessage) {}); err != nil {
		t.Fatalf("second chat: %v", err)
	}
}

func TestSoloSandboxCreateFailure(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{failRun: true}
	s := newSandboxService(t, db, ds)
	agent, _ := s.skills.Get("agentA")
	row := &models.Sandbox{Name: "grasp-sb-fail", Profile: agent.Name, Purpose: models.SandboxPurposeSolo, ThreadID: "fail", Status: "creating", Token: "test-password"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	s.startAgentContainer(row.ID, row.Name, agent.Name, row.ThreadID, "fail-run", row.Token, nil, agent, agentContainerExtra{Resident: true})
	if err := db.First(row, row.ID).Error; err != nil || row.Status != "error" || !row.CleanupPending {
		t.Fatalf("failed create: status=%q cleanup=%v err=%v", row.Status, row.CleanupPending, err)
	}
}

func TestSandboxOnReadySeesPersistedResidentAndConnectedACP(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{acpPort: port})
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing resident fixture agent")
	}
	row := &models.Sandbox{
		Name: "grasp-sb-ready", Profile: agent.Name, Purpose: models.SandboxPurposeSolo,
		ThreadID: "ready-thread", Status: models.SandboxStatusCreating, Token: "test-password",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Destroy(context.Background(), row.ID) })
	called := false
	s.startAgentContainer(row.ID, row.Name, row.Profile, row.ThreadID, "ready-run", row.Token, nil, agent, agentContainerExtra{
		Resident: true,
		OnReady: func() {
			called = true
			var saved models.Sandbox
			if err := db.First(&saved, row.ID).Error; err != nil || saved.Status != models.SandboxStatusRunning || saved.LastActiveAt == nil {
				t.Fatalf("resident record at OnReady: status=%q active=%v err=%v", saved.Status, saved.LastActiveAt, err)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			live := s.live[row.ID]
			if live == nil || live.acp == nil || !live.acp.IsConnected() || live.sb == nil || live.sb.Name != saved.Name {
				t.Fatal("running Sandbox handle and ACP session were not visible at OnReady")
			}
		},
	})
	if !called {
		t.Fatal("resident never reached OnReady")
	}
}

func TestSandboxHelpers(t *testing.T) {
	vars := map[string]string{"A": "1", "B": "2"}
	specs := sandboxops.ResolveAgentMCP([]sandbox.MCPServerSpec{
		{Name: "grasp-tool", URL: "${A}"},
		{Name: "cmd", Command: "run ${B}", Args: []string{"${A}"}, Env: map[string]string{"E": "${B}"}},
		{Name: "empty"},      // no url/cmd -> dropped
		{Name: "", URL: "x"}, // no name -> dropped
	}, vars)
	if len(specs) != 2 {
		t.Fatalf("resolveAgentMCP got %d specs", len(specs))
	}
	if sandboxops.ResolveAgentMCP(nil, vars) != nil {
		t.Fatal("resolveAgentMCP nil")
	}
	if !sandboxops.HasGraspToolSpec(specs) {
		t.Fatal("hasGraspToolSpec")
	}
	if sandboxops.HasGraspToolSpec(nil) {
		t.Fatal("hasGraspToolSpec nil should be false")
	}

	js := runtime.MCPServersJSON(specs)
	if len(js) == 0 || !strings.Contains(string(js), "grasp-tool") {
		t.Fatalf("MCPServersJSON: %s", js)
	}

	if truncErr(nil) != "" {
		t.Fatal("truncErr nil")
	}
	long := strings.Repeat("e", 600)
	if len(truncErr(fmt.Errorf("%s", long))) != 500 {
		t.Fatal("truncErr should cap at 500")
	}

	if randID() == "" {
		t.Fatal("randID empty")
	}
}

func TestFilterAgentPlatformMCPDropsDuplicates(t *testing.T) {
	specs := sandboxops.FilterAgentMCP(sandboxops.ResolveAgentMCP([]sandbox.MCPServerSpec{
		{Name: "grasp-tool", URL: "${GRASP_ARTIFACT_URL}"},
		{Name: "duplicate", URL: "http://grasp/mcp/runs/a"},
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
	specs := sandboxops.ResolveAgentMCP([]sandbox.MCPServerSpec{
		{Name: "server-log", URL: "https://logs.example/mcp", Headers: map[string]string{"Authorization": "Bearer ${LOG_CENTER_TOKEN}"}},
		{Name: "grasp-tool", URL: "${GRASP_ARTIFACT_URL}", Headers: map[string]string{"Authorization": "Bearer ${GRASP_ARTIFACT_TOKEN}"}},
	}, vars)
	if len(specs) != 2 {
		t.Fatalf("specs=%d", len(specs))
	}
	byName := map[string]sandbox.MCPServerSpec{}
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

func TestAlignChatModelDoesNotRestartWhenUnread(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{})
	selected := "aux"
	posts := 0
	gets := 0
	failGet := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/login" && r.Method == http.MethodPost:
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test-cookie", Path: "/"})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/api/models" && r.Method == http.MethodGet:
			gets++
			if failGet {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"selected": selected})
		case r.URL.Path == "/api/model" && r.Method == http.MethodPost:
			posts++
			var body struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			selected = body.Model
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"selected":"` + body.Model + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	row := &models.Sandbox{Name: "grasp-sb-align", Host: host, ACPPort: port, Token: "secret", Status: "running"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sw, err := svc.AlignChatSettings(ctx, row.ID, "aux2", "", "")
	changed := sw.Restarted
	if err == nil || !errors.Is(err, ErrChatModelUnknown) {
		t.Fatalf("unread: changed=%v err=%v", changed, err)
	}
	if posts != 0 {
		t.Fatalf("unread model restarted the agent: posts=%d", posts)
	}

	failGet = false
	sw, err = svc.AlignChatSettings(ctx, row.ID, "aux", "", "")
	changed = sw.Restarted
	if err != nil || changed {
		t.Fatalf("matching model: changed=%v err=%v", changed, err)
	}
	if posts != 0 {
		t.Fatalf("matching model posted: %d", posts)
	}

	sw, err = svc.AlignChatSettings(ctx, row.ID, "aux2", "", "")
	if changed = sw.Restarted; err != nil || !changed || sw.Resumed || posts != 1 || selected != "aux2" {
		t.Fatalf("switch: changed=%v posts=%d selected=%q err=%v", changed, posts, selected, err)
	}
	if gets < 2 {
		t.Fatalf("gets=%d", gets)
	}
}

func residentRecord(row *models.Sandbox) *sandboxapi.Resident {
	return (*sandboxapi.Resident)(row)
}
