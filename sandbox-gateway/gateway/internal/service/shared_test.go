package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"
)

func sharedService(t *testing.T) (*SandboxService, *fake.Driver) {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	s, d, db := provisioningService(t)
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	s.store.C, err = cluster.Open(pg, owner, url, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.store.C.Close)
	return s, d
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
