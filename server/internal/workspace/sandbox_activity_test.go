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
