package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"sandbox-gateway/internal/dbtest"

	"gorm.io/gorm"
)

func provisioningService(t *testing.T) (*SandboxService, *fake.Driver, *gorm.DB) {
	t.Helper()
	pg, _ := dbtest.Postgres(t)
	db, err := database.Open(pg)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	drv := fake.New()
	svc := New(drv, store.New(db), Config{Pool: fixturePool(), Image: "test-image:local", WorkspaceDir: "/root/workspace", FinalizeTimeout: 2 * time.Second, Resources: testResources()})
	return svc, drv, db
}

func assertProvisioningFinished(t *testing.T, svc *SandboxService, id string) {
	t.Helper()
	mu := svc.lifecycleMutex(id)
	mu.Lock()
	defer mu.Unlock()
	if _, active := svc.provisioning.Load(id); active {
		t.Fatal("finished provisioning still suppresses startup recovery")
	}
}

func TestReconcileCannotFailCreateBeforeAsyncProvisioningStarts(t *testing.T) {
	svc, drv, db := provisioningService(t)
	persisted := make(chan string, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	if err := db.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("test:hold-create-handoff", func(tx *gorm.DB) {
		if sb, ok := tx.Statement.Dest.(*models.Sandbox); ok && tx.Error == nil {
			persisted <- sb.ID
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := svc.Create(t.Context(), CreateRequest{}); done <- err }()
	var id string
	select {
	case id = <-persisted:
	case <-time.After(2 * time.Second):
		t.Fatal("create did not commit its record")
	}
	svc.ReconcileOnStartup(t.Context())
	row, err := svc.Get(id)
	if err != nil || row.Status != models.StatusCreating || row.Error != "" {
		t.Fatalf("startup recovery invalidated an accepted create: %+v %v", row, err)
	}
	if status, _ := drv.Status(t.Context(), id); status != driver.StatusNotFound {
		t.Fatalf("fixture did not hold the create handoff: %s", status)
	}
	releaseOnce.Do(func() { close(release) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, svc, id)
	assertProvisioningFinished(t, svc, id)
}

type handoffDriver struct {
	*fake.Driver
	operation string
	entered   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func (d *handoffDriver) wait(ctx context.Context) error {
	d.once.Do(func() { close(d.entered) })
	select {
	case <-d.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *handoffDriver) Create(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	if d.operation == "cold-start" {
		if err := d.wait(ctx); err != nil {
			return nil, err
		}
	}
	return d.Driver.Create(ctx, spec)
}

func (d *handoffDriver) Status(ctx context.Context, id string) (driver.Status, error) {
	if d.operation == "retained-start" {
		if err := d.wait(ctx); err != nil {
			return "", err
		}
	}
	return d.Driver.Status(ctx, id)
}

func (d *handoffDriver) Reinstall(ctx context.Context, spec driver.Spec, preserve bool) error {
	if err := d.wait(ctx); err != nil {
		return err
	}
	return d.Driver.Reinstall(ctx, spec, preserve)
}

func TestReconcileCannotTakeOverStartOrReinstallHandoff(t *testing.T) {
	for _, operation := range []string{"cold-start", "retained-start", "reinstall"} {
		t.Run(operation, func(t *testing.T) {
			svc, base, db := provisioningService(t)
			sb, err := svc.Create(t.Context(), CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, svc, sb.ID)
			assertProvisioningFinished(t, svc, sb.ID)
			if operation == "cold-start" {
				if err := svc.Stop(t.Context(), sb.ID, 1); err != nil {
					t.Fatal(err)
				}
			} else if operation == "retained-start" {
				if err := base.Stop(t.Context(), sb.ID); err != nil {
					t.Fatal(err)
				}
			}
			drv := &handoffDriver{Driver: base, operation: operation, entered: make(chan struct{}), release: make(chan struct{})}
			svc.drv = drv
			persisted, release := make(chan struct{}), make(chan struct{})
			var once atomic.Bool
			var releaseOnce, driverReleaseOnce sync.Once
			t.Cleanup(func() {
				releaseOnce.Do(func() { close(release) })
				driverReleaseOnce.Do(func() { close(drv.release) })
			})
			if err := db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("test:hold-resume-handoff", func(tx *gorm.DB) {
				if row, ok := tx.Statement.Dest.(*models.Sandbox); ok && row.Status == models.StatusCreating && tx.Error == nil && once.CompareAndSwap(false, true) {
					close(persisted)
					<-release
				}
			}); err != nil {
				t.Fatal(err)
			}
			inventoryRead := make(chan struct{})
			var inventoryOnce sync.Once
			if err := db.Callback().Query().After("gorm:query").Register("test:observe-reconcile-inventory", func(tx *gorm.DB) {
				if _, ok := tx.Statement.Dest.(*[]models.Sandbox); ok {
					inventoryOnce.Do(func() { close(inventoryRead) })
				}
			}); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				if operation == "reinstall" {
					done <- svc.Reinstall(t.Context(), sb.ID, true)
				} else {
					done <- svc.StartPrepared(t.Context(), sb.ID, driver.StartOptions{})
				}
			}()
			select {
			case <-persisted:
			case <-time.After(2 * time.Second):
				t.Fatal("operation did not persist the handoff")
			}
			reconciled := make(chan struct{})
			go func() { svc.ReconcileOnStartup(t.Context()); close(reconciled) }()
			select {
			case <-inventoryRead:
			case <-time.After(2 * time.Second):
				t.Fatal("reconcile did not read the handoff record")
			}
			// The accepted operation owns this handoff. Startup recovery must
			// finish without waiting for its slow provider/readiness work.
			select {
			case <-reconciled:
			case <-time.After(time.Second):
				t.Fatal("startup recovery waited for an active provisioning handoff")
			}
			releaseOnce.Do(func() { close(release) })
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			select {
			case <-drv.entered:
			case <-time.After(time.Second):
				t.Fatal("reconcile replaced creating status and suppressed the requested operation")
			}
			row, err := svc.Get(sb.ID)
			if err != nil || row.Status != models.StatusCreating {
				t.Fatalf("operation reported ready before its readiness completed: %+v %v", row, err)
			}
			driverReleaseOnce.Do(func() { close(drv.release) })
			waitSvcRunning(t, svc, sb.ID)
			assertProvisioningFinished(t, svc, sb.ID)
		})
	}
}

func TestFailedProvisioningPersistenceDoesNotSuppressLaterReconcile(t *testing.T) {
	for _, operation := range []string{"create", "cold-start", "retained-start", "reinstall"} {
		t.Run(operation, func(t *testing.T) {
			svc, base, db := provisioningService(t)
			var id string
			if operation != "create" {
				sb, err := svc.Create(t.Context(), CreateRequest{})
				if err != nil {
					t.Fatal(err)
				}
				id = sb.ID
				waitSvcRunning(t, svc, id)
				assertProvisioningFinished(t, svc, id)
				if operation == "cold-start" {
					if err := svc.Stop(t.Context(), id, 1); err != nil {
						t.Fatal(err)
					}
				} else if operation == "retained-start" {
					if err := base.Stop(t.Context(), id); err != nil {
						t.Fatal(err)
					}
				}
			}
			failure := errors.New("cannot persist provisioning")
			reject := func(tx *gorm.DB) {
				if sb, ok := tx.Statement.Dest.(*models.Sandbox); ok && sb.Status == models.StatusCreating {
					id = sb.ID
					tx.AddError(failure)
				}
			}
			if err := db.Callback().Create().Before("gorm:create").Register("test:reject-create", reject); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Update().Before("gorm:update").Register("test:reject-start", reject); err != nil {
				t.Fatal(err)
			}
			var err error
			switch operation {
			case "create":
				_, err = svc.Create(t.Context(), CreateRequest{})
			case "reinstall":
				err = svc.Reinstall(t.Context(), id, true)
			default:
				err = svc.StartPrepared(t.Context(), id, driver.StartOptions{})
			}
			if !errors.Is(err, failure) {
				t.Fatalf("persistence failure lost: %v", err)
			}
			assertProvisioningFinished(t, svc, id)
		})
	}
}

func TestReconcileStillRecoversProvisioningLeftByCrashedProcess(t *testing.T) {
	for _, cold := range []bool{false, true} {
		for _, state := range []string{models.StatusCreating, models.StatusPulling} {
			t.Run(fmt.Sprintf("cold-%t-%s", cold, state), func(t *testing.T) {
				svc, drv, st := testService(t)
				sb, err := svc.Create(t.Context(), CreateRequest{})
				if err != nil {
					t.Fatal(err)
				}
				waitSvcRunning(t, svc, sb.ID)
				assertProvisioningFinished(t, svc, sb.ID)
				sb, err = svc.Get(sb.ID)
				if err != nil {
					t.Fatal(err)
				}
				originalSpec := sb.SpecJSON
				sb.Status, sb.WorkloadReleased = state, cold
				if err := st.Save(t.Context(), sb); err != nil {
					t.Fatal(err)
				}
				if !cold {
					if err := drv.Destroy(t.Context(), sb.ID); err != nil {
						t.Fatal(err)
					}
				}
				// A new process has no active attempt. Even a leftover cold
				// workload being alive does not prove its files were restored.
				restarted := New(drv, st, svc.cfg)
				restarted.ReconcileOnStartup(t.Context())
				row, err := restarted.Get(sb.ID)
				if err != nil || row.Status != models.StatusError || row.Error == "" || row.SpecJSON != originalSpec || row.WorkloadReleased != cold {
					t.Fatalf("crashed operation was hidden or declared ready: %+v %v", row, err)
				}
				if cold {
					if err := restarted.StartPrepared(t.Context(), sb.ID, driver.StartOptions{}); err != nil {
						t.Fatal(err)
					}
					waitSvcRunning(t, restarted, sb.ID)
					assertProvisioningFinished(t, restarted, sb.ID)
				}
			})
		}
	}
}

type replacementResult struct {
	*fake.Driver
	calls   atomic.Int32
	timeout bool
}

func (d *replacementResult) Reinstall(ctx context.Context, spec driver.Spec, keep bool) error {
	d.calls.Add(1)
	if err := d.Driver.Reinstall(ctx, spec, keep); err != nil {
		return err
	}
	if d.timeout {
		return context.DeadlineExceeded
	}
	return nil
}

type transientReadiness struct {
	*replacementResult
	failed atomic.Bool
}

func (d *transientReadiness) Status(ctx context.Context, id string) (driver.Status, error) {
	if d.calls.Load() > 0 && d.failed.CompareAndSwap(false, true) {
		return driver.StatusError, errors.New("provider returned 503")
	}
	return d.Driver.Status(ctx, id)
}

func TestReinstallRetriesReadiness(t *testing.T) {
	for _, lost := range []bool{true, false} {
		t.Run(fmt.Sprintf("lost-reply-%t", lost), func(t *testing.T) {
			s, base := sharedService(t)
			ctx := t.Context()
			d := &transientReadiness{replacementResult: &replacementResult{Driver: base, timeout: lost}}
			s.drv = d
			sb, err := s.Create(ctx, CreateRequest{})
			if err != nil {
				t.Fatal(err)
			}
			waitSvcRunning(t, s, sb.ID)
			if err = s.Reinstall(ctx, sb.ID, true); err != nil {
				t.Fatal(err)
			}
			if err = s.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			cur, err := s.Get(sb.ID)
			if err != nil || !d.failed.Load() || cur.Status != models.StatusRunning || pendingReinstall(cur) || d.calls.Load() != 1 {
				t.Fatal("failed to recover readiness after temporary lookup failure", err)
			}
		})
	}
}

func TestReinstallChecksAmbiguousResult(t *testing.T) {
	s, base := sharedService(t)
	ctx := t.Context()
	d := &replacementResult{Driver: base, timeout: true}
	s.drv = d
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	if err := s.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	peer := New(d, s.store, s.cfg)
	for range 3 {
		peer.ReconcileOnStartup(ctx)
	}
	cur, err := peer.Get(sb.ID)
	if err != nil || cur.Status != models.StatusRunning || pendingReinstall(cur) || d.calls.Load() != 1 {
		t.Fatal("failed to confirm the successful replacement after a timeout", err)
	}
}

func TestSingleProcessRetriesReinstallCommit(t *testing.T) {
	s, base, db := provisioningService(t)
	ctx := t.Context()
	d := &replacementResult{Driver: base}
	s.drv = d
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	assertProvisioningFinished(t, s, sb.ID)
	var rejected atomic.Bool
	if err := db.Callback().Update().Before("gorm:update").Register("test:reject-confirm", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*models.Sandbox); ok && d.calls.Load() > 0 && !pendingReinstall(row) && rejected.CompareAndSwap(false, true) {
			tx.AddError(errors.New("temporary write error"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reinstall(ctx, sb.ID, true); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if !rejected.Load() {
		t.Fatal("confirmation fault was not injected")
	}
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	cur, err := s.Get(sb.ID)
	if err != nil || cur.Status != models.StatusRunning || pendingReinstall(cur) || d.calls.Load() != 1 {
		t.Fatal("failed to retry confirmation without repeating reinstall", err)
	}
}

func TestLostPreparationReply(t *testing.T) {
	s, base, db := provisioningService(t)
	ctx := t.Context()
	d := &replacementResult{Driver: base}
	s.drv = d
	sb, err := s.Create(ctx, CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	assertProvisioningFinished(t, s, sb.ID)
	before, err := s.Get(sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	var lost atomic.Bool
	if err = db.Callback().Update().After("gorm:commit_or_rollback_transaction").Register("test:lost-preparation", func(tx *gorm.DB) {
		if v, ok := tx.Statement.Dest.(*models.Sandbox); ok && pendingReinstall(v) && lost.CompareAndSwap(false, true) {
			tx.AddError(errors.New("lost reply"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.Reinstall(ctx, sb.ID, false); err == nil || !lost.Load() {
		t.Fatal("expected lost reply")
	}
	for range 3 {
		s.RetryReinstallProbes(ctx)
	}
	cur, err := s.Get(sb.ID)
	if err != nil || cur.Status != models.StatusRunning || cur.EnvJSON != before.EnvJSON || pendingReinstall(cur) || d.calls.Load() != 0 {
		t.Fatal("preparation was not safely cancelled", err)
	}
	if err = s.Reinstall(ctx, sb.ID, false); err != nil {
		t.Fatal(err)
	}
	assertProvisioningFinished(t, s, sb.ID)
	if d.calls.Load() != 1 {
		t.Fatal("explicit retry did not run once")
	}
}

func TestLocalStartupRetriesBusyGuest(t *testing.T) {
	s, d, _ := provisioningService(t)
	ctx := t.Context()
	const id = "busy"
	if err := s.store.Create(ctx, &models.Sandbox{ID: id, Status: models.StatusPulling}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, driver.Spec{ID: id}); err != nil {
		t.Fatal(err)
	}
	lock := s.lifecycleMutex(id)
	lock.Lock()
	s.ReconcileOnStartup(ctx)
	s.RetryReinstallProbes(ctx)
	lock.Unlock()
	s.RetryReinstallProbes(ctx)
	sb, err := s.Get(id)
	if err != nil || sb.Status != models.StatusRunning {
		t.Fatal("busy startup guest was not revisited", err)
	}
}
