package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/cocofhu/grasp/link"
)

func TestBootstrapRejectsIncompleteInputs(t *testing.T) {
	for _, edit := range []func(*link.Bootstrap){
		func(b *link.Bootstrap) { b.Grant = "" }, func(b *link.Bootstrap) { b.Token = "" },
		func(b *link.Bootstrap) { b.Files = nil }, func(b *link.Bootstrap) { b.Files[0].Size = 0 },
		func(b *link.Bootstrap) { b.Files[0].Role = "other" }, func(b *link.Bootstrap) { b.Files[0].Digest = "bad" },
		func(b *link.Bootstrap) { b.Files[1] = b.Files[0] }, func(b *link.Bootstrap) { b.Until = time.Now().Add(-time.Minute) },
	} {
		b := testBatch()
		edit(b)
		if validBatch(b, true) {
			t.Fatal("invalid batch accepted")
		}
	}
}

func testBatch() *link.Bootstrap {
	return &link.Bootstrap{Grant: "1.synthetic", Token: "synthetic-private-source", Until: time.Now().Add(time.Minute),
		Files: []link.BootFile{{Role: "git", Digest: strings.Repeat("a", 64), Size: 1}, {Role: "runtime", Digest: strings.Repeat("b", 64), Size: 2}}}
}

func TestMergeEnv(t *testing.T) {
	base := map[string]string{"A": "1", "B": "2"}
	out := mergeEnv(base, map[string]string{"B": "override", "C": "3"})
	if out["A"] != "1" || out["B"] != "override" || out["C"] != "3" {
		t.Fatalf("merged wrong: %v", out)
	}
	if base["B"] != "2" {
		t.Fatal("base mutated")
	}
	if got := mergeEnv(nil, nil); len(got) != 0 {
		t.Fatalf("nil,nil should be empty, got %v", got)
	}
}

func testResources() config.ResourcePolicy {
	return config.ResourcePolicy{Defaults: config.ResourceDefaults{
		DefaultCPUCores: 2,
		DefaultMemoryMB: 4096,
		DefaultDiskGi:   25,
		MaxCPUCores:     8,
		MaxMemoryMB:     16384,
		MaxDiskGi:       500,
	}}
}

func testDB(t *testing.T) *store.Store {
	t.Helper()
	pg, _ := dbtest.Postgres(t)
	db, err := database.Open(pg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return store.New(db)
}

func testService(t *testing.T) (*SandboxService, *fake.Driver, *store.Store) {
	t.Helper()
	st := testDB(t)
	drv := fake.New()
	svc := New(drv, st, Config{Pool: fixturePool(),
		Image:           "test-image:local",
		WorkspaceDir:    "/root/workspace",
		FinalizeTimeout: 2 * time.Second,
		Resources:       testResources(),
	})
	poolDelivery(t, svc, "https://pool.invalid", "http://reader.invalid")
	return svc, drv, st
}

type failCreateDriver struct {
	*fake.Driver
	createErr error
}

func (f *failCreateDriver) Create(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	return f.Driver.Create(ctx, spec)
}

type failOpsDriver struct {
	*fake.Driver
	startErr   error
	destroyErr error
	reinstall  error
	endpoints  error
	logsErr    error
	logsTail   int
	listErr    error
}

func (f *failOpsDriver) Start(ctx context.Context, id string) error {
	if f.startErr != nil {
		return f.startErr
	}
	return f.Driver.Start(ctx, id)
}
func (f *failOpsDriver) Destroy(ctx context.Context, id string) error {
	if f.destroyErr != nil {
		return f.destroyErr
	}
	return f.Driver.Destroy(ctx, id)
}
func (f *failOpsDriver) Reinstall(ctx context.Context, spec driver.Spec, preserveData bool) error {
	if f.reinstall != nil {
		return f.reinstall
	}
	return f.Driver.Reinstall(ctx, spec, preserveData)
}
func (f *failOpsDriver) Logs(ctx context.Context, id string, tail int) (string, error) {
	f.logsTail = tail
	if f.logsErr != nil {
		return "", f.logsErr
	}
	return f.Driver.Logs(ctx, id, tail)
}
func (f *failOpsDriver) List(ctx context.Context) ([]*driver.Handle, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.Driver.List(ctx)
}

func TestCreatePersistsBootstrap(t *testing.T) {
	svc, drv, st := testService(t)
	svc.cfg.Delivery, _ = NewDelivery("https://pool.invalid", "https://source.invalid")
	sb, err := svc.Create(t.Context(), CreateRequest{Env: map[string]string{"FOO": "bar"}, Bootstrap: testBatch()})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := st.Get(context.Background(), sb.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	env, err := got.Env()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(env["GRASP_RUNTIME_URL"], "https://pool.invalid/bootstrap/"+sb.ID+"/") || !strings.HasPrefix(env["SANDBOX_INJECT_HEADERS"], "Authorization: Bearer ") || strings.Contains(got.EnvJSON+got.SpecJSON, "synthetic-private-source") {
		t.Fatal("invalid guest authorization")
	}
	if env["FOO"] != "bar" {
		t.Fatalf("user env lost: %v", env)
	}
	deadline := time.Now().Add(2 * time.Second)
	for drv.LastCreate() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if created := drv.LastCreate(); created == nil || created.Env["GRASP_RUNTIME_URL"] != env["GRASP_RUNTIME_URL"] {
		t.Fatalf("driver Create did not receive the bootstrap ticket: %+v", created)
	}
}

func TestReinstallRotatesPersistedBootstrap(t *testing.T) {
	svc, drv, _ := testService(t)
	svc.cfg.Delivery, _ = NewDelivery("https://pool.invalid", "https://source.invalid")
	sb, err := svc.Create(t.Context(), CreateRequest{Bootstrap: testBatch()})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(sb.ID)
		if cur != nil && cur.Status == "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := svc.Reinstall(context.Background(), sb.ID, true); err != nil {
		t.Fatalf("Reinstall: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, called := drv.LastReinstall(); called {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	spec, preserve, called := drv.LastReinstall()
	if !called {
		t.Fatal("driver Reinstall never called")
	}
	if spec.Env["GRASP_RUNTIME_URL"] == "" || spec.Env["GRASP_RUNTIME_URL"] == drv.LastCreate().Env["GRASP_RUNTIME_URL"] {
		t.Fatal("reinstalled guest reused its previous ticket")
	}
	if !preserve {
		t.Fatal("preserveData not forwarded")
	}
}

func TestCreateResourceOverLimit(t *testing.T) {
	svc, _, _ := testService(t)
	_, err := svc.Create(context.Background(), CreateRequest{CPUCores: 99})
	if err == nil {
		t.Fatal("expected resource error")
	}
}

func waitSvcRunning(t *testing.T, svc *SandboxService, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(id)
		if cur != nil && cur.Status == "running" {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("%s not running", id)
}

func TestStopDestroyList(t *testing.T) {
	svc, drv, st := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{Labels: map[string]string{"k": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)

	list, err := svc.List(ListFilter{})
	if err != nil || len(list) < 1 {
		t.Fatalf("List: %v len=%d", err, len(list))
	}
	filtered, err := svc.List(ListFilter{Labels: map[string]string{"k": "v"}})
	if err != nil || len(filtered) != 1 || filtered[0].ID != sb.ID {
		t.Fatalf("List by label: %v %+v", err, filtered)
	}
	miss, err := svc.List(ListFilter{Labels: map[string]string{"k": "other"}})
	if err != nil || len(miss) != 0 {
		t.Fatalf("List miss: %v len=%d", err, len(miss))
	}

	if err := svc.Stop(context.Background(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Get(context.Background(), sb.ID)
	if got.Status != "stopped" || !got.WorkloadReleased || got.SpecJSON == "" {
		t.Fatalf("stop lost recreation state: %+v", got)
	}
	stLive, err := drv.Status(context.Background(), sb.ID)
	if err != nil || stLive != driver.StatusNotFound {
		t.Fatalf("driver status=%s err=%v", stLive, err)
	}

	if err := svc.Destroy(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	_, err = st.Get(context.Background(), sb.ID)
	if err == nil {
		t.Fatal("record should be gone")
	}
	if err := svc.Destroy(context.Background(), "missing"); err != nil {
		t.Fatalf("destroy missing must be idempotent: %v", err)
	}
}

func TestDestroyByName(t *testing.T) {
	svc, _, st := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	got, err := st.Get(context.Background(), sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name == "" || got.Name == sb.ID {
		// Name is updated to driver-native resource name after provision.
		t.Fatalf("expected driver name, got %q", got.Name)
	}
	if err := svc.Destroy(context.Background(), got.Name); err != nil {
		t.Fatalf("destroy by name: %v", err)
	}
	if _, err := st.Get(context.Background(), sb.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("record should be gone, got %v", err)
	}
}

func TestSweepOrphans(t *testing.T) {
	svc, drv, _ := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)

	// Orphan: present in driver, absent from store. Old enough to pass min-age.
	drv.SeedOrphan("orphan-old", time.Now().Add(-time.Hour))
	// Young orphan should be skipped when min-age is set.
	svc.cfg.OrphanGCMinAge = 10 * time.Minute
	drv.SeedOrphan("orphan-young", time.Now().Add(-time.Minute))

	n, err := svc.SweepOrphans(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("removed=%d want 1", n)
	}
	live, err := drv.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, h := range live {
		ids[h.ID] = true
	}
	if !ids[sb.ID] {
		t.Fatal("tracked sandbox must remain")
	}
	if ids["orphan-old"] {
		t.Fatal("old orphan should be destroyed")
	}
	if !ids["orphan-young"] {
		t.Fatal("young orphan should be kept")
	}

	svc.cfg.OrphanGCMinAge = 0
	n, err = svc.SweepOrphans(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("second sweep removed=%d want 1", n)
	}
}

func TestSweepOrphansStopsOnCancel(t *testing.T) {
	svc, drv, _ := testService(t)
	drv.SeedOrphan("orphan", time.Now().Add(-time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if n, err := svc.SweepOrphans(ctx); n != 0 || err == nil {
		t.Fatalf("cancelled sweep removed=%d err=%v", n, err)
	}
	live, _ := drv.List(context.Background())
	if len(live) != 1 {
		t.Fatalf("orphan must survive a cancelled sweep, live=%d", len(live))
	}
}

func TestStartNotFound(t *testing.T) {
	svc, _, _ := testService(t)
	if err := svc.StartPrepared(context.Background(), "nope", driver.StartOptions{}); err == nil {
		t.Fatal("expected error")
	}
	if err := svc.Stop(context.Background(), "nope", 1); err == nil {
		t.Fatal("expected error")
	}
}

func TestStartResume(t *testing.T) {
	svc, _, st := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	if err := svc.Stop(context.Background(), sb.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartPrepared(context.Background(), sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	got, _ := st.Get(context.Background(), sb.ID)
	if got.Status != "running" {
		t.Fatalf("%s", got.Status)
	}
}

func TestReconcileOnStartup(t *testing.T) {
	svc, drv, st := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)

	// Mark as stopped in driver; reconcile should sync.
	if err := drv.Stop(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	svc.ReconcileOnStartup(context.Background())
	got, err := st.Get(context.Background(), sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "stopped" {
		t.Fatalf("reconcile stopped: %s", got.Status)
	}

	// Restart in driver then reconcile → running with a runtime binding
	if err := drv.Start(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	svc.ReconcileOnStartup(context.Background())
	got, _ = st.Get(context.Background(), sb.ID)
	if got.Status != "running" {
		t.Fatalf("reconcile running: %s", got.Status)
	}
	if mustBinding(t, got) == "" {
		t.Fatal("missing runtime identity")
	}

	// Destroy driver resource → not found → error status
	if err := drv.Destroy(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	svc.ReconcileOnStartup(context.Background())
	got, _ = st.Get(context.Background(), sb.ID)
	if got.Status != "error" {
		t.Fatalf("reconcile missing: %s err=%s", got.Status, got.Error)
	}

	// Already error + not found stays error
	svc.ReconcileOnStartup(context.Background())
	got2, _ := st.Get(context.Background(), sb.ID)
	if got2.Status != "error" {
		t.Fatalf("%s", got2.Status)
	}
}

func TestStatusPassthrough(t *testing.T) {
	svc, _, _ := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	live, err := svc.Status(context.Background(), sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if live != driver.StatusRunning {
		t.Fatalf("%s", live)
	}
	_, err = svc.Status(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStatusRecordsProviderSideChanges(t *testing.T) {
	svc, drv, st := testService(t)
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	stored := func() *models.Sandbox {
		t.Helper()
		got, err := st.Get(context.Background(), sb.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// The provider pauses the guest on expiry without a gateway Stop.
	if err := drv.Stop(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	if live, err := svc.Status(context.Background(), sb.ID); err != nil || live != driver.StatusStopped {
		t.Fatalf("status %s: %v", live, err)
	}
	if got := stored(); got.Status != models.StatusStopped {
		t.Fatalf("stored status %q after provider pause", got.Status)
	}

	if err := drv.Start(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Status(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	if got := stored(); got.Status != models.StatusRunning {
		t.Fatalf("stored status %q after resume", got.Status)
	}

	// The provider kills the guest; the record stays but reports the loss.
	if err := drv.Destroy(context.Background(), sb.ID); err != nil {
		t.Fatal(err)
	}
	if live, err := svc.Status(context.Background(), sb.ID); err != nil || live != driver.StatusNotFound {
		t.Fatalf("status %s: %v", live, err)
	}
	if got := stored(); got.Status != models.StatusError || got.Error == "" {
		t.Fatalf("stored status %q error %q after provider kill", got.Status, got.Error)
	}
}

func waitSvcError(t *testing.T, svc *SandboxService, id string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(id)
		if cur != nil && cur.Status == "error" {
			return cur.Error
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("%s not error", id)
	return ""
}

func TestCreateDriverErrorMarksRecord(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	drv := &failCreateDriver{Driver: base, createErr: errors.New("provision failed")}
	svc := New(drv, st, Config{Pool: fixturePool(),
		Image: "i", FinalizeTimeout: 500 * time.Millisecond, Resources: testResources(),
	})
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatalf("Create should accept immediately: %v", err)
	}
	if sb.Status != "creating" {
		t.Fatalf("status=%q", sb.Status)
	}
	msg := waitSvcError(t, svc, sb.ID)
	if !strings.Contains(msg, "provision failed") {
		t.Fatalf("error=%q", msg)
	}
}

func TestFailMissingSandbox(t *testing.T) {
	svc, _, _ := testService(t)
	svc.fail(t.Context(), "does-not-exist", "ignored")
}

func TestDriverOpErrors(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	drv := &failOpsDriver{Driver: base}
	svc := New(drv, st, Config{Pool: fixturePool(),
		Image: "i", FinalizeTimeout: 2 * time.Second, Resources: testResources(),
	})
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)

	drv.startErr = errors.New("start boom")
	if err := svc.StartPrepared(context.Background(), sb.ID, driver.StartOptions{}); err == nil {
		t.Fatal("start")
	}
	drv.startErr = nil
	drv.destroyErr = errors.New("release boom")
	if err := svc.Stop(context.Background(), sb.ID, 1); err == nil {
		t.Fatal("stop")
	}
	drv.destroyErr = errors.New("destroy boom")
	// Keep cleanup intent and identity until the provider confirms resource release.
	if err := svc.Destroy(context.Background(), sb.ID); !errors.Is(err, drv.destroyErr) {
		t.Fatalf("destroy failure was swallowed: %v", err)
	}
	if got, err := st.Get(context.Background(), sb.ID); err != nil || got.Status != models.StatusDeleting || got.Error == "" {
		t.Fatalf("lost cleanup intent: %+v %v", got, err)
	}
	drv.destroyErr = nil
	if err := svc.Destroy(context.Background(), sb.ID); err != nil {
		t.Fatalf("cleanup retry failed: %v", err)
	}
	if _, err := st.Get(context.Background(), sb.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("successful retry retained record: %v", err)
	}

	sb2, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb2.ID)

	drv.reinstall = errors.New("reinstall boom")
	if err := svc.Reinstall(context.Background(), sb2.ID, false); err != nil {
		t.Fatalf("Reinstall returns sync nil, got %v", err)
	}
	msg := waitSvcError(t, svc, sb2.ID)
	if !strings.Contains(msg, "reinstall") {
		t.Fatalf("error=%q", msg)
	}
}

func TestReinstallNotFoundAndWorkspaceFromEnv(t *testing.T) {
	svc, drv, st := testService(t)
	if err := svc.Reinstall(context.Background(), "missing", true); err == nil {
		t.Fatal("expected not found")
	}
	sb, err := svc.Create(context.Background(), CreateRequest{
		Env: map[string]string{"WORKSPACE_DIR": "/from/env"},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	if err := svc.Reinstall(context.Background(), sb.ID, true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if spec, _, _ := drv.LastReinstall(); spec != nil && spec.WorkspaceDir == "/from/env" {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	spec, _, called := drv.LastReinstall()
	if !called {
		t.Fatal("reinstall not called")
	}
	if spec.WorkspaceDir != "/from/env" {
		t.Fatalf("workspace=%q", spec.WorkspaceDir)
	}
	_ = st
}

func TestLogsDefaultsTailAndPropagatesErrors(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	drv := &failOpsDriver{Driver: base}
	svc := New(drv, st, Config{Pool: fixturePool(),
		Image: "i", FinalizeTimeout: 2 * time.Second, Resources: testResources(),
	})
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, sb.ID)
	base.SetLogs(sb.ID, "sandbox output")

	out, err := svc.Logs(context.Background(), sb.ID, 0)
	if err != nil || out != "sandbox output" {
		t.Fatalf("Logs=%q err=%v", out, err)
	}
	if drv.logsTail != 5000 {
		t.Fatalf("default tail=%d", drv.logsTail)
	}

	drv.logsErr = driver.ErrLogsUnsupported
	if _, err := svc.Logs(context.Background(), sb.ID, 10); !errors.Is(err, ErrLogsUnsupported) {
		t.Fatalf("unsupported error=%v", err)
	}
	drv.logsErr = errors.New("logs failed")
	if _, err := svc.Logs(context.Background(), sb.ID, 10); err == nil || err.Error() != "logs failed" {
		t.Fatalf("driver error=%v", err)
	}
	if _, err := svc.Logs(context.Background(), "missing", 10); err == nil {
		t.Fatal("missing sandbox should fail before driver Logs")
	}
}

func TestRunOrphanGCStopsOnCancelAndHandlesSweepError(t *testing.T) {
	svc, _, _ := testService(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.RunOrphanGC(ctx)

	st := testDB(t)
	drv := &failOpsDriver{Driver: fake.New(), listErr: errors.New("list failed")}
	svc = New(drv, st, Config{Pool: fixturePool(), OrphanGCInterval: time.Hour})
	svc.RunOrphanGC(ctx)
}

type pullGateDriver struct {
	*fake.Driver
	mu       sync.Mutex
	present  bool
	pulls    int
	pullErr  error
	pullSlow time.Duration
}

func (p *pullGateDriver) ImagePresent(ctx context.Context, image string) (bool, error) {
	_ = ctx
	_ = image
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.present, nil
}

func (p *pullGateDriver) PullImage(ctx context.Context, image string) error {
	_ = image
	p.mu.Lock()
	p.pulls++
	delay := p.pullSlow
	err := p.pullErr
	p.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.present = true
	p.mu.Unlock()
	return nil
}

func TestCreatePullsMissingImageAndReportsPulling(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	gate := &pullGateDriver{Driver: base, present: false, pullSlow: 80 * time.Millisecond}
	svc := New(gate, st, Config{Pool: fixturePool(),
		Image:           "ghcr.io/cocofhu/universal-sandbox:test",
		WorkspaceDir:    "/root/workspace",
		FinalizeTimeout: 3 * time.Second, Resources: testResources(),
	})

	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	sawPulling := false
	for time.Now().Before(deadline) {
		cur, gerr := svc.Get(sb.ID)
		if gerr != nil {
			t.Fatal(gerr)
		}
		if cur.Status == models.StatusPulling {
			sawPulling = true
			break
		}
		if cur.Status == models.StatusRunning || cur.Status == models.StatusError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sawPulling {
		t.Fatal("expected status=pulling while image missing")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(sb.ID)
		if cur != nil && cur.Status == models.StatusRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cur, _ := svc.Get(sb.ID)
	if cur.Status != models.StatusRunning {
		t.Fatalf("status=%s want running err=%q", cur.Status, cur.Error)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.pulls != 1 {
		t.Fatalf("pulls=%d want 1", gate.pulls)
	}
}

func TestCreateSkipsPullWhenImagePresent(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	gate := &pullGateDriver{Driver: base, present: true}
	svc := New(gate, st, Config{Pool: fixturePool(),
		Image: "local:tag", WorkspaceDir: "/root/workspace", FinalizeTimeout: 2 * time.Second, Resources: testResources(),
	})
	sb, err := svc.Create(context.Background(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.Get(sb.ID)
		if cur != nil && (cur.Status == models.StatusRunning || cur.Status == models.StatusError) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.pulls != 0 {
		t.Fatalf("pulls=%d want 0 when image present", gate.pulls)
	}
}

func TestConcurrentCreateSharesOnePull(t *testing.T) {
	st := testDB(t)
	base := fake.New()
	gate := &pullGateDriver{Driver: base, present: false, pullSlow: 120 * time.Millisecond}
	svc := New(gate, st, Config{Pool: fixturePool(),
		Image: "shared:tag", WorkspaceDir: "/root/workspace", FinalizeTimeout: 5 * time.Second, Resources: testResources(),
	})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Create(context.Background(), CreateRequest{}); err != nil {
				t.Errorf("create: %v", err)
			}
		}()
	}
	wg.Wait()
	time.Sleep(400 * time.Millisecond)
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.pulls != 1 {
		t.Fatalf("pulls=%d want 1 for concurrent same image", gate.pulls)
	}
}

func TestSelectedE2BTemplateDefaultsPersistThroughCreateAndReinstall(t *testing.T) {
	svc, drv, _ := testService(t)
	svc.cfg.Image = "standard"
	svc.cfg.Resources = config.ResourcePolicy{Templates: map[string]config.E2BTemplateConfig{
		"standard": {TemplateID: "one", CPUCores: 2, MemoryMB: 3072, DiskGi: 20},
		"large":    {TemplateID: "two", CPUCores: 8, MemoryMB: 16384, DiskGi: 80},
	}}
	for _, requestImage := range []string{"", "large"} {
		sb, err := svc.Create(t.Context(), CreateRequest{Image: requestImage})
		if err != nil {
			t.Fatal(err)
		}
		waitSvcRunning(t, svc, sb.ID)
		expected := svc.cfg.Resources.Templates[sb.Image]
		spec, ok := drv.SpecOf(sb.ID)
		if !ok || spec.Resources.CPUCores != expected.CPUCores || spec.Resources.MemoryMB != expected.MemoryMB || spec.Resources.DiskGi != expected.DiskGi {
			t.Fatal("selected template defaults not provisioned")
		}
		if err := svc.Reinstall(t.Context(), sb.ID, false); err != nil {
			t.Fatal(err)
		}
		waitSvcRunning(t, svc, sb.ID)
		reinstalled, _, called := drv.LastReinstall()
		if !called || reinstalled.Image != sb.Image || reinstalled.Resources.MemoryMB != expected.MemoryMB {
			t.Fatal("reinstall lost selected environment")
		}
	}
	before, err := svc.List(ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(t.Context(), CreateRequest{Image: "large", MemoryMB: 8192}); err == nil {
		t.Fatal("mismatched template accepted")
	}
	after, err := svc.List(ListFilter{})
	if err != nil || len(after) != len(before) {
		t.Fatal("invalid request persisted a sandbox")
	}
}

func fixturePool() Pool {
	return Pool{ID: "local", Servers: "https://grasp.example", Secret: strings.Repeat("x", 40)}
}

func mustBinding(t *testing.T, row *models.Sandbox) string {
	t.Helper()
	metadata, err := SavedMetadata(row)
	if err != nil {
		t.Fatal(err)
	}
	return metadata.RuntimeBinding
}
