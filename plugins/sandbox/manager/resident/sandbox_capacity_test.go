package resident

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	identityconfig "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestSharedCapacityAcrossIndependentServiceConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-capacity.db")
	checkSharedCapacityAcrossIndependentServiceConnections(t, func() (*gorm.DB, error) {
		return databasetest.OpenSQLiteTest(path)
	})
}

func TestPostgresSharedCapacityAcrossIndependentServiceConnections(t *testing.T) {
	cfg := storageconfig.DatabaseConfig{Driver: "postgres", DSN: databasetest.PostgresDSN(t)}
	root := filepath.Join(t.TempDir(), "payloads")
	checkSharedCapacityAcrossIndependentServiceConnections(t, func() (*gorm.DB, error) {
		return databasetest.OpenWithFiles(cfg, root)
	})
}

func TestMySQLSharedCapacityAcrossIndependentServiceConnections(t *testing.T) {
	cfg := storageconfig.DatabaseConfig{Driver: "mysql", DSN: databasetest.MySQLDSN(t)}
	root := filepath.Join(t.TempDir(), "payloads")
	checkSharedCapacityAcrossIndependentServiceConnections(t, func() (*gorm.DB, error) {
		return databasetest.OpenWithFiles(cfg, root)
	})
}

func checkSharedCapacityAcrossIndependentServiceConnections(t *testing.T, open func() (*gorm.DB, error)) {
	t.Helper()
	var services []*SandboxService
	for range 2 {
		db, err := open()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		services = append(services, NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 3}, ledgertest.Writer(db)))
	}
	results := make(chan error, 20)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			results <- services[i%2].createSandboxRow(&sandboxrecord.Resident{Name: fmt.Sprintf("multipool-%d", i), ProjectOwner: "alice", ProjectID: fmt.Sprintf("multipool-%d", i), Status: "creating"})
		})
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
			continue
		}
		var limit ErrSandboxLimit
		if !errors.As(err, &limit) {
			t.Fatal(err)
		}
	}
	if accepted != 3 {
		t.Fatalf("independent connections admitted %d, want 3", accepted)
	}
	checkLivePolicy(t, services[0], services[1])
}

func checkLivePolicy(t *testing.T, a, b *SandboxService) {
	t.Helper()
	settings := installation.NewSettingsService(a.db, a, func() *identityconfig.Config { return &identityconfig.Config{} })
	set := func(n int) {
		if _, err := settings.UpdateWithBrand(map[string]int{installationapi.KeyMaxSandboxes: n}, installationapi.BrandPatch{}); err != nil {
			t.Fatal(err)
		}
		if got, err := b.Capacity(); err != nil || got.Limit != n || got.Used != 3 {
			t.Fatalf("stale capacity: %+v %v", got, err)
		}
	}
	add := func() error {
		return b.createSandboxRow(&sandboxrecord.Resident{Name: "late", ProjectOwner: "alice", ProjectID: "late", Status: "creating"})
	}
	set(1)
	var limit ErrSandboxLimit
	if err := add(); !errors.As(err, &limit) || limit.Max != 1 {
		t.Fatalf("stale low limit: %v", err)
	}
	set(4)
	if err := add(); err != nil {
		t.Fatal(err)
	}

}

func TestSharedCapacityConcurrentProjects(t *testing.T) {
	db := newTestDB(t)
	svc := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 3}, ledgertest.Writer(db))
	var wg sync.WaitGroup
	results := make(chan error, 30)
	for i := range 30 {
		wg.Go(func() {
			projectID := fmt.Sprintf("project-%d", i)
			results <- svc.createSandboxRow(&sandboxrecord.Resident{Name: fmt.Sprintf("capacity-%d", i), ProjectID: projectID, ProjectOwner: "alice", Status: "creating"})
		})
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
			continue
		}
		var limit ErrSandboxLimit
		if !errors.As(err, &limit) {
			t.Fatal(err)
		}
	}
	if success != 3 {
		t.Fatalf("admitted %d, want 3", success)
	}
	svc.SetMaxSandboxes(1)
	capacity, err := svc.Capacity()
	if err != nil || capacity.Used != 3 || capacity.Limit != 1 {
		t.Fatalf("lowering cap evicted resources: %+v %v", capacity, err)
	}
}

func TestSharedCapacityResumeAndUncertainRelease(t *testing.T) {
	db := newTestDB(t)
	svc := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 1}, ledgertest.Writer(db))
	row := sandboxschema.Sandbox{Name: "restore", Status: "stopped"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	owner, unpin, err := svc.holdWorkspace(t.Context(), row.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	release, err := svc.reserveSandbox(row.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.createSandboxRow(&sandboxrecord.Resident{Name: "new", ProjectOwner: "alice", ProjectID: "new", Status: "creating"}); err == nil {
		t.Fatal("creation raced past recovery reservation")
	}
	release(false)
	release(true) // a completed callback must never re-acquire the slot
	c, err := svc.Capacity()
	if err != nil || c.Used != 0 {
		t.Fatalf("unallocated reservation did not roll back: %+v %v", c, err)
	}
	release, err = svc.reserveSandbox(row.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).Update("status", "error").Error; err != nil {
		t.Fatal(err)
	}
	release(false)
	c, err = svc.Capacity()
	if err != nil || c.Used != 1 {
		t.Fatalf("uncertain resource release returned capacity: %+v %v", c, err)
	}
}

func TestSharedCapacityLateRollbackAfterTakeover(t *testing.T) {
	db := newTestDB(t)
	a := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 1}, ledgertest.Writer(db))
	b := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 1}, ledgertest.Writer(db))
	row := sandboxschema.Sandbox{Name: "takeover", Status: "stopped"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	first, relinquish, err := a.holdWorkspace(t.Context(), row.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := a.reserveSandbox(row.ID, first)
	relinquish()
	if err != nil {
		t.Fatal(err)
	}

	current, unpin, err := b.holdWorkspace(t.Context(), row.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	// Close the interrupted attempt, then reserve for a new recovery before
	// the old controller's delayed rollback arrives.
	if err := sandboxrecords.NewRecords(db).ReleaseOwnedRecovery(row.ID, current); err != nil {
		t.Fatal(err)
	}
	release, err := b.reserveSandbox(row.ID, current)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := b.reserveSandbox(row.ID, current)
	if err != nil {
		t.Fatal(err)
	}
	duplicate(false)
	if _, err := a.reserveSandbox(row.ID, first); err == nil {
		t.Fatal("stale controller entered the reservation")
	}
	rollback(false)
	if c, err := b.Capacity(); err != nil || c.Used != 1 {
		t.Fatalf("late rollback freed the new controller's slot: %+v %v", c, err)
	}
	for range 2 {
		release(false)
		if c, err := a.Capacity(); err != nil || c.Used != 0 {
			t.Fatalf("current writer release: %+v %v", c, err)
		}
	}
}

func TestSharedCapacityDatabaseFailureIsNotZero(t *testing.T) {
	db := newTestDB(t)
	svc := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	if err := db.Migrator().DropTable(&sandboxschema.Sandbox{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Capacity(); err == nil {
		t.Fatal("failed inventory reported empty")
	}
	if err := svc.createSandboxRow(&sandboxrecord.Resident{Name: "blocked", ProjectOwner: "alice", ProjectID: "blocked", Status: "creating"}); err == nil {
		t.Fatal("admitted without inventory")
	}
}

func TestSharedCapacityHandoffDoesNotPublishRunning(t *testing.T) {
	db := newTestDB(t)
	svc := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 1}, ledgertest.Writer(db))
	row := sandboxschema.Sandbox{Name: "incomplete-restore", Status: "stopped"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	owner, unpin, err := svc.holdWorkspace(t.Context(), row.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	release, err := svc.reserveSandbox(row.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	// External provisioning has started, but the verified recovery state has
	// not been committed. Neither completion nor a repeated rollback may
	// announce readiness or allow another workload to take this slot.
	release(true)
	release(false)
	if err := db.First(&row, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "resuming" {
		t.Fatalf("unfinished recovery was published as %q", row.Status)
	}
	c, err := svc.Capacity()
	if err != nil || c.Used != 1 {
		t.Fatalf("unfinished recovery returned capacity: %+v %v", c, err)
	}
	var limit ErrSandboxLimit
	err = svc.createSandboxRow(&sandboxrecord.Resident{Name: "blocked", ProjectOwner: "alice", ProjectID: "blocked", Status: "creating"})
	if !errors.As(err, &limit) {
		t.Fatalf("admitted while recovery is unconfirmed: %v", err)
	}
	if !errors.Is(err, sandboxapi.ErrCapacity) {
		t.Fatalf("capacity rejection does not match the runtime sentinel: %v", err)
	}
}

type admissionPolicy struct {
	installationapi.CapacityPolicy
	db           database.Handle
	locked       *gorm.DB
	limitFailure error
}

func (p *admissionPolicy) Acquire(ctx context.Context) error {
	if !database.InTransaction(ctx) {
		return errors.New("missing capacity transaction")
	}
	p.locked = p.db.For(ctx)
	return p.CapacityPolicy.Acquire(ctx)
}

func (p *admissionPolicy) Limit(ctx context.Context, fallback int) (int, error) {
	if !database.InTransaction(ctx) {
		return p.CapacityPolicy.Limit(ctx, fallback)
	}
	if p.locked == nil || p.locked != p.db.For(ctx) {
		return 0, errors.New("capacity limit read before lock or on another transaction")
	}
	p.locked = nil
	return 0, p.limitFailure
}

func TestInjectedCapacityPolicyBlocksCreationAndRestoration(t *testing.T) {
	db := newTestDB(t)
	stores := sandboxtest.ResidentStores(db)
	failure := errors.New("installation policy unavailable")
	stores.Capacity = &admissionPolicy{CapacityPolicy: stores.Capacity, db: database.NewHandle(db), limitFailure: failure}
	svc := NewSandboxService(stores, nil, nil, nil, SandboxOptions{Max: 2}, ledgertest.Writer(db))
	if err := svc.createSandboxRow(&sandboxrecord.Resident{Name: "new", ProjectID: "new", ProjectOwner: "alice", Status: "creating"}); !errors.Is(err, failure) {
		t.Fatalf("creation ignored policy failure: %v", err)
	}
	row := sandboxschema.Sandbox{Name: "restore", Status: "stopped", ProjectID: "existing", ProjectOwner: "alice"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	owner, unpin, err := svc.holdWorkspace(t.Context(), row.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unpin()
	if release, err := svc.reserveSandbox(row.ID, owner); !errors.Is(err, failure) || release != nil {
		t.Fatalf("recovery ignored policy failure: %v", err)
	}
	if c, err := svc.Capacity(); err != nil || c.Used != 0 {
		t.Fatalf("failed admission leaked a slot: %+v %v", c, err)
	}
}
