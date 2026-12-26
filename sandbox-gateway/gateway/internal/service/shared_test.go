package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"gorm.io/gorm"
)

func sharedService(t *testing.T) (*SandboxService, *fake.Driver) {
	t.Helper()
	if os.Getenv("TEST_REDIS_URL") == "" {
		t.Skip("dedicated Redis required")
	}
	s, d, db := provisioningService(t)
	s.store.C = openTestCluster(t, db)
	return s, d
}

func openTestCluster(t *testing.T, db *gorm.DB) *cluster.Cluster {
	t.Helper()
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cluster.Open(pg, owner, os.Getenv("TEST_REDIS_URL"), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// Open another connection pool for the same private schema.
func replicaDB(t *testing.T) *gorm.DB {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	return db
}

func replicaStore(t *testing.T) *store.Store {
	t.Helper()
	db := replicaDB(t)
	st := store.New(db)
	st.C = openTestCluster(t, db)
	return st
}

func TestSharedReconcileSkipsBusyRecords(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	for _, v := range []struct{ id, status string }{{"ready", models.StatusCreating}, {"deleting", models.StatusDeleting}, {"busy", models.StatusCreating}} {
		if err := s.store.Create(ctx, &models.Sandbox{ID: v.id, Name: v.id, Status: v.status}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Create(ctx, driver.Spec{ID: v.id}); err != nil {
			t.Fatal(err)
		}
		if v.id != "ready" {
			release, err := s.store.C.Lock(ctx, "lifecycle/"+v.id)
			if err != nil {
				t.Fatal(err)
			}
			defer release.Release()
		}
	}
	sweep, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	s.ReconcileOnStartup(sweep)
	s.retryDeletes(sweep)
	if sweep.Err() != nil {
		t.Fatal("busy records exhausted sweep time")
	}
	for id, want := range map[string]string{"ready": models.StatusRunning, "busy": models.StatusCreating, "deleting": models.StatusDeleting} {
		sb, err := s.Get(id)
		if err != nil || sb.Status != want {
			t.Fatalf("%s: %+v %v", id, sb, err)
		}
	}
}

func TestSharedStatusYieldsToLifecycle(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	sb := &models.Sandbox{ID: "starting", Status: models.StatusStopped}
	if err := s.store.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, driver.Spec{ID: sb.ID}); err != nil {
		t.Fatal(err)
	}
	release, err := s.store.C.Lock(ctx, "lifecycle/"+sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release.Release()
	read, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if st, err := s.Status(read, sb.ID); err != nil || st != driver.StatusRunning || read.Err() != nil {
		t.Fatal(st, err, read.Err())
	}
	sb.Status = models.StatusCreating
	if err := s.store.Save(ctx, sb); err != nil {
		t.Fatal(err)
	}
}

type takeoverDriver struct {
	*fake.Driver
	status driver.Status
}

func (d *takeoverDriver) Status(context.Context, string) (driver.Status, error) { return d.status, nil }

func TestSharedRecoveryUsesOneProbePerPass(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	drv := &takeoverDriver{Driver: d, status: driver.StatusPending}
	s.drv = drv
	const id = "pending"
	if err := s.store.Create(ctx, &models.Sandbox{ID: id, Status: models.StatusCreating}); err != nil {
		t.Fatal(err)
	}
	s.ReconcileOnStartup(ctx)
	if _, active := s.provisioning.Load(id); active {
		t.Fatal("recovery left a process-local poller")
	}
	drv.status = driver.StatusRunning
	s.ReconcileOnStartup(ctx)
	if sb, err := s.Get(id); err != nil || sb.Status != models.StatusRunning {
		t.Fatal(sb, err)
	}
}
func TestSharedStopClearsUnconfirmedOffer(t *testing.T) {
	s, _ := sharedService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	id := sb.ID
	waitSvcRunning(t, s, id)
	if _, _, err := s.PrepareFileStop(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.store.C.Read(ctx, "stop/"+id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale offer: %v", err)
	}
}

func TestSharedOrphanSweepSkipsBusyLifecycle(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	for _, id := range []string{"busy", "free"} {
		if _, err := d.Create(ctx, driver.Spec{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.store.C.Lock(ctx, "lifecycle/busy")
	if err != nil {
		t.Fatal(err)
	}
	scan, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	n, err := s.SweepOrphans(scan)
	g.Release()
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if st, err := d.Status(ctx, "busy"); err != nil || st != driver.StatusRunning {
		t.Fatal(st, err)
	}
	if n, err := s.SweepOrphans(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

type interruptedCreate struct {
	*fake.Driver
	started chan struct{}
}

func (d *interruptedCreate) Create(ctx context.Context, _ driver.Spec) (*driver.Handle, error) {
	close(d.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestDrainCancelsProvisioningAndReleasesGuard(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	started := make(chan struct{})
	s.drv = &interruptedCreate{Driver: d, started: started}
	s.cfg.FinalizeTimeout = time.Minute
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("provisioning did not start")
	}
	drain, stop := context.WithCancel(ctx)
	stop()
	if err := s.Drain(drain); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	g, err := s.store.C.TryLock(ctx, "lifecycle/"+sb.ID)
	if err != nil || g == nil {
		t.Fatal("guard left behind", err)
	}
	defer g.Release()
	cur, err := s.Get(sb.ID)
	if err != nil || cur.Status != models.StatusCreating {
		t.Fatal("shutdown overwrote interrupted create", cur, err)
	}
}

func TestSharedObservedStatusAndCorruptRecord(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	sb := &models.Sandbox{ID: "guest", Name: "native", Status: models.StatusStopped}
	if err := s.store.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, driver.Spec{ID: sb.ID}); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, sb.ID); err != nil || st != driver.StatusRunning {
		t.Fatal(st, err)
	}
	if v, err := s.Get(sb.ID); err != nil || v.Status != models.StatusRunning {
		t.Fatal(v, err)
	}
	if _, err := s.store.C.DB.ExecContext(ctx, "UPDATE sandboxes SET spec='invalid' WHERE id=$1", sb.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get(sb.ID); err == nil || v != nil {
		t.Fatal("partial record returned by id")
	}
	if v, err := s.store.GetByName(ctx, sb.Name); err == nil || v != nil {
		t.Fatal("partial record returned by name")
	}
}

type backgroundDriver struct {
	*fake.Driver
	busy bool
}

func (d *backgroundDriver) TryStatus(ctx context.Context, id string) (driver.Status, bool, error) {
	if d.busy {
		return "", false, nil
	}
	st, err := d.Driver.Status(ctx, id)
	return st, true, err
}
func (d *backgroundDriver) TryDestroy(ctx context.Context, id string) (bool, error) {
	if d.busy {
		return false, nil
	}
	return true, d.Driver.Destroy(ctx, id)
}

func TestSharedRecoverySkipsProviderMaintenance(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	probe := &backgroundDriver{Driver: d, busy: true}
	s.drv = probe
	for _, status := range []string{models.StatusCreating, models.StatusDeleting} {
		if err := s.store.Create(ctx, &models.Sandbox{ID: status, Name: status, Status: status}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Create(ctx, driver.Spec{ID: status}); err != nil {
			t.Fatal(err)
		}
	}
	s.ReconcileOnStartup(ctx)
	for _, status := range []string{models.StatusCreating, models.StatusDeleting} {
		if v, err := s.Get(status); err != nil || v.Status != status {
			t.Fatal(v, err)
		}
	}
	probe.busy = false
	s.ReconcileOnStartup(ctx)
	if v, err := s.Get(models.StatusCreating); err != nil || v.Status != models.StatusRunning {
		t.Fatal(v, err)
	}
	if v, err := s.Get(models.StatusDeleting); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(v, err)
	}
}

func TestInterruptedReinstallCannotAdoptPreviousWorkload(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	// Use a new owner so the initial worker has fully released its guard.
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	old, ok := d.SpecOf(sb.ID)
	if !ok {
		t.Fatal("missing original workload")
	}
	blocked := &blockingReinstallDriver{Driver: d, entered: make(chan struct{}), release: make(chan struct{})}
	installing := New(blocked, s.store, s.cfg)
	if err := installing.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocked.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reinstall did not start")
	}
	drain, cancel := context.WithCancel(ctx)
	cancel()
	if err := installing.Drain(drain); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	peer := New(d, s.store, s.cfg)
	peer.ReconcileOnStartup(ctx)
	row, err := peer.Get(sb.ID)
	if err != nil || row.Status != models.StatusError {
		t.Fatal("previous workload accepted after interrupted reinstall", err)
	}
	if st, err := peer.Status(ctx, sb.ID); err != nil || st != driver.StatusError {
		t.Fatal("old instance advertised as ready", st, err)
	}
	if err := peer.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err == nil {
		t.Fatal("started unconfirmed workload")
	}
	if err := peer.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, peer, sb.ID)
	cur, ok := d.SpecOf(sb.ID)
	row, err = peer.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := SavedMetadata(row)
	if err != nil || !ok || meta.RuntimeBinding != binding(cur.Env) || meta.RuntimeBinding == binding(old.Env) {
		t.Fatal("runtime binding does not match replacement", err)
	}
}

type lostReinstallReply struct {
	*fake.Driver
	replaced chan struct{}
}

func (d *lostReinstallReply) Reinstall(ctx context.Context, spec driver.Spec, keep bool) error {
	if err := d.Driver.Reinstall(ctx, spec, keep); err != nil {
		return err
	}
	close(d.replaced)
	<-ctx.Done()
	return ctx.Err()
}

func TestTakeoverAfterReplacementBeforeReply(t *testing.T) {
	s, d := sharedService(t)
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	interrupted := &lostReinstallReply{Driver: d, replaced: make(chan struct{})}
	a := New(interrupted, s.store, s.cfg)
	if err := a.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-interrupted.replaced:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement did not start")
	}
	drain, stop := context.WithCancel(ctx)
	stop()
	if err := a.Drain(drain); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	b := New(d, s.store, s.cfg)
	b.ReconcileOnStartup(ctx)
	cur, err := b.Get(sb.ID)
	if err != nil || cur.Status != models.StatusRunning || pendingReinstall(cur) {
		t.Fatal("matching replacement was not recovered", err)
	}
	actual, ok := d.SpecOf(sb.ID)
	saved, err := SavedMetadata(cur)
	if err != nil || !ok || saved.RuntimeBinding != binding(actual.Env) {
		t.Fatal("recovered incorrect binding", err)
	}
}

type busyGeneration struct {
	*fake.Driver
	probes int
}

func (d *busyGeneration) ReinstallID(ctx context.Context, id string) (string, error) {
	d.probes++
	if d.probes == 1 {
		return "", errors.New("provider temporarily busy")
	}
	return d.Driver.ReinstallID(ctx, id)
}

func TestExpiredReinstallRetriesOnlyObservation(t *testing.T) {
	t.Run("shared", func(t *testing.T) {
		s, d := sharedService(t)
		testReinstallProbeRetry(t, s, d)
	})
	t.Run("outbound", func(t *testing.T) {
		s, d, _ := testService(t)
		testReinstallProbeRetry(t, s, d)
	})
}

func testReinstallProbeRetry(t *testing.T, s *SandboxService, d *fake.Driver) {
	t.Helper()
	ctx := t.Context()
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(row)
	if err != nil {
		t.Fatal(err)
	}
	spec.ReinstallID = "confirmed"
	if err := saveSpec(row, spec); err != nil {
		t.Fatal(err)
	}
	row.Status = models.StatusCreating
	if err := s.store.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := d.Reinstall(ctx, spec, true); err != nil {
		t.Fatal(err)
	}
	original, _, _ := d.LastReinstall()
	// Compare two persisted timestamps at PostgreSQL precision.
	row, err = s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &busyGeneration{Driver: d}
	cfg := s.cfg
	cfg.FinalizeTimeout = time.Nanosecond
	b := New(provider, s.store, cfg)
	b.ReconcileOnStartup(ctx)
	first, err := b.Get(sb.ID)
	if err != nil || first.Status != models.StatusCreating || !first.UpdatedAt.Equal(row.UpdatedAt) {
		t.Fatal("transient probe error changed replacement intent", err)
	}
	retry := b.ReconcileOnStartup
	if b.store.C == nil {
		retry = b.RetryReinstallProbes
	}
	retry(ctx)
	retry(ctx)
	cur, err := b.Get(sb.ID)
	if err != nil || cur.Status != models.StatusRunning || pendingReinstall(cur) || provider.probes != 2 {
		t.Fatal("failed to confirm replacement on retry", err)
	}
	if latest, _, _ := d.LastReinstall(); latest != original {
		t.Fatal("replayed provider reinstall")
	}
}

type slowReconcileDriver struct {
	*fake.Driver
	deleting chan struct{}
}

func (d *slowReconcileDriver) Destroy(ctx context.Context, id string) error {
	select {
	case d.deleting <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

func (d *slowReconcileDriver) Status(ctx context.Context, id string) (driver.Status, error) {
	if id == "slow" {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return d.Driver.Status(ctx, id)
}

func slowReconcileService(t *testing.T, blocker string) (*SandboxService, *slowReconcileDriver) {
	t.Helper()
	s, base := sharedService(t)
	d := &slowReconcileDriver{Driver: base, deleting: make(chan struct{}, 1)}
	s.drv = d
	for _, row := range []*models.Sandbox{
		{ID: "ready", Status: models.StatusCreating, CreatedAt: time.Now().Add(-time.Hour)},
		{ID: "slow", Status: blocker},
	} {
		if err := s.store.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		if _, err := base.Create(t.Context(), driver.Spec{ID: row.ID}); err != nil {
			t.Fatal(err)
		}
	}
	return s, d
}

func TestSlowDeleteDoesNotBlockRecovery(t *testing.T) {
	s, d := slowReconcileService(t, models.StatusDeleting)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); s.ReconcileOnStartup(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case <-d.deleting:
	case <-ctx.Done():
		t.Fatal("delete retry not attempted")
	}
	for {
		sb, err := s.Get("ready")
		if err == nil && sb.Status == models.StatusRunning {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("slow delete blocked recovery")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if sb, err := s.Get("slow"); err != nil || sb.Status != models.StatusDeleting {
		t.Fatal("lost pending delete", err)
	}
}

func TestRecoveryRotatesBetweenReplicas(t *testing.T) {
	s, d := slowReconcileService(t, models.StatusRunning)
	for range 2 {
		peer := New(d, s.store, s.cfg)
		ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
		peer.ReconcileOnStartup(ctx)
		stop()
	}
	if row, err := s.Get("ready"); err != nil || row.Status != models.StatusRunning {
		t.Fatal("slow first probe starved later rows", err)
	}
}

func TestRecoveryProgressWhileInventoryGrows(t *testing.T) {
	s, d := sharedService(t)
	peers := []*SandboxService{s, New(d, s.store, s.cfg)}
	ctx := t.Context()
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		if err := s.store.Create(ctx, &models.Sandbox{ID: id, Status: models.StatusCreating}); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for pass := range 6 {
		if err := s.store.Create(ctx, &models.Sandbox{ID: string(rune('p' + pass)), Status: models.StatusCreating}); err != nil {
			t.Fatal(err)
		}
		ids, _, err := s.store.ReconcileIDs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		bounded, cancel := context.WithCancel(ctx)
		visits := 0
		peers[pass%2].scanIDs(bounded, "observe", ids, func(_ context.Context, id string) {
			seen[id] = true
			visits++
			if visits == 2 {
				cancel()
			}
		})
		cancel()
	}
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		if !seen[id] {
			t.Fatalf("unvisited %s, saw %v", id, seen)
		}
	}
}
