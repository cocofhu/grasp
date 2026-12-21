package workspace

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSandboxActivityAcrossConnections(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: driver}
			switch driver {
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			default:
				cfg.Path = filepath.Join(root, "test.db")
			}
			open := func() *gorm.DB {
				t.Helper()
				db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = database.Close(db) })
				return db
			}
			first, second := open(), open()
			checkSandboxActivity(t, first, second)
			checkExclusiveActivity(t, first, second)
			checkWorkerRenewal(t, first, second)
		})
	}
}

func checkSandboxActivity(t *testing.T, db, peer *gorm.DB) {
	t.Helper()
	first, second := NewSandboxCapacityLock(db), NewSandboxCapacityLock(peer)
	ctx := t.Context()
	track := func(l *SandboxCapacityLock) func() {
		t.Helper()
		release, err := l.Track(ctx, "launch")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return release
	}
	check := func(want bool) {
		t.Helper()
		if active, err := second.Active(ctx, "launch"); err != nil || active != want {
			t.Fatalf("active=%v, want %v, err=%v", active, want, err)
		}
	}
	release := track(first)
	check(true)
	other := track(second)
	release()
	check(true)
	other()
	check(false)
	track(first)
	if err := db.Model(&models.Setting{}).Where(map[string]any{"value": "launch"}).
		Update("updated_at", time.Now().Add(-2*activityTTL)).Error; err != nil {
		t.Fatal(err)
	}
	check(false)
}

func checkExclusiveActivity(t *testing.T, db, peer *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	first, second := NewSandboxCapacityLock(db), NewSandboxCapacityLock(peer)
	type claim struct {
		ctx     context.Context
		release func()
		err     error
	}
	start := make(chan struct{})
	results := make(chan claim, 2)
	for _, owner := range []*SandboxCapacityLock{first, second} {
		go func() {
			<-start
			owned, release, err := owner.TryTrack(ctx, "transition.1")
			results <- claim{owned, release, err}
		}()
	}
	close(start)
	var winner claim
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Error(got.err)
		}
		if got.release != nil {
			t.Cleanup(got.release)
			if winner.release != nil {
				t.Error("two owners acquired the same resident")
			}
			winner = got
		}
	}
	if winner.release == nil {
		t.Fatal("neither control plane acquired the resident")
	}
	if err := CheckSandboxActivity(winner.ctx); err != nil {
		t.Fatal(err)
	}
	// A crashed owner stops renewing. Its delayed release must leave
	// the replacement registration intact.
	if err := db.Model(&models.Setting{}).Where(map[string]any{"value": "transition.1"}).
		Update("updated_at", time.Now().Add(-2*activityTTL)).Error; err != nil {
		t.Fatal(err)
	}
	owned, next, err := second.TryTrack(ctx, "transition.1")
	if err != nil || next == nil {
		t.Fatalf("expired registration blocked recovery: %v", err)
	}
	defer next()
	if err := CheckSandboxActivity(winner.ctx); err == nil {
		t.Fatal("expired owner can still modify the guest")
	}
	winner.release()
	if winner.ctx.Err() == nil {
		t.Fatal("release did not cancel the worker")
	}
	if err := CheckSandboxActivity(owned); err != nil {
		t.Fatal(err)
	}
	if active, err := first.Active(ctx, "transition.1"); err != nil || !active {
		t.Fatalf("replacement registration lost: %v", err)
	}
}

// Exercise the heartbeat itself rather than waiting for the production ticker.
func checkWorkerRenewal(t *testing.T, db, peer *gorm.DB) {
	t.Helper()
	lock := NewSandboxCapacityLock(db)
	request, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	worker, release, err := lock.TrackWorker(request, "resume.2")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	disconnect()
	child, done, err := lock.TryTrack(worker, "transition.2")
	if err != nil || done == nil {
		t.Fatalf("nested claim: %v", err)
	}
	defer done()
	var row models.Setting
	if err := peer.Where(map[string]any{"value": "resume.2"}).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	setAge := func(age time.Duration) {
		t.Helper()
		if err := peer.Model(&row).Update("updated_at", time.Now().Add(-age)).Error; err != nil {
			t.Fatal(err)
		}
	}
	heartbeat, cancel := context.WithCancel(worker)
	defer cancel()
	setAge(activityTTL / 2)
	if !lock.renew(row, cancel) || heartbeat.Err() != nil {
		t.Fatal("live worker lost its lease")
	}
	if err := peer.First(&row).Error; err != nil || time.Since(row.UpdatedAt) > activityTTL/4 {
		t.Fatalf("registration was not refreshed: %v, %v", row.UpdatedAt, err)
	}
	if err := CheckSandboxActivity(child); err != nil {
		t.Fatal(err)
	}
	setAge(2 * activityTTL)
	if err := CheckSandboxActivity(child); err == nil {
		t.Fatal("transition hid the expired parent resume")
	}
	if lock.renew(row, cancel) || heartbeat.Err() == nil {
		t.Fatal("late heartbeat revived the previous owner")
	}
	if active, err := lock.Active(t.Context(), "resume.2"); err != nil || active {
		t.Fatalf("expired worker still active: %v, %v", active, err)
	}
}

func TestActivityRenewalFailureCancelsWorker(t *testing.T) {
	db, err := databasetest.OpenSQLite(filepath.Join(t.TempDir(), "activity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	lock := NewSandboxCapacityLock(db)
	worker, done, err := lock.TrackWorker(t.Context(), "launch.1")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var row models.Setting
	if err := db.Where(map[string]any{"value": "launch.1"}).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER fail_heartbeat BEFORE UPDATE ON settings BEGIN SELECT RAISE(ABORT,'offline'); END").Error; err != nil {
		t.Fatal(err)
	}
	operation, cancel := context.WithCancel(worker)
	defer cancel()
	if !lock.renew(row, cancel) || operation.Err() == nil {
		t.Fatal("a failed renewal must cancel work and retain the registration until release")
	}
	if err := CheckSandboxActivity(operation); err == nil {
		t.Fatal("cancelled worker still owns the activity")
	}
	if active, err := lock.Active(t.Context(), "launch.1"); err != nil || !active {
		t.Fatalf("lost protection for in-flight work: %v, %v", active, err)
	}
	if err := CheckSandboxActivity(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lock.TrackWorker(operation, "launch.2"); err == nil {
		t.Fatal("accepted a cancelled registration")
	}
}
