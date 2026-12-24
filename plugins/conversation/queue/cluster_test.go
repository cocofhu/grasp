package turnqueue

import (
	"errors"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// The CI drill uses separate connection pools and the real primary clock.
// Do not replace it with an UPDATE of expires_at: a database disconnection
// must produce a bounded takeover without cooperation from the first node.
func TestClusterConnectionLoss(t *testing.T) {
	if os.Getenv("GRASP_CLUSTER_TEST") != "1" {
		t.Skip("run scripts/check-cluster.py to exercise real lease expiry")
	}
	t.Parallel()
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverMySQL:    databasetest.MySQLDSN,
		config.DatabaseDriverPostgres: databasetest.PostgresDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			t.Parallel()
			verifyConnectionLoss(t, config.DatabaseConfig{Driver: driver, DSN: dsn(t)})
		})
	}
}

func awaitExpiry(t *testing.T, b *PendingStore, payload []byte, start time.Time) {
	t.Helper()
	for {
		expired, err := b.Abandoned(payload)
		if err != nil {
			t.Fatal(err)
		}
		if expired {
			break
		}
		if time.Since(start) > leaseDuration+4*time.Second {
			t.Fatal("lost owner did not expire")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func verifyConnectionLoss(t *testing.T, cfg config.DatabaseConfig) {
	t.Helper()

	root := t.TempDir()
	open := func() *gorm.DB {
		db, err := databasetest.OpenWithFiles(cfg, root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		return db
	}
	original, peer := open(), open()
	a, b := NewPendingStore(original).Fenced(), NewPendingStore(peer).Fenced()
	const key = "handoff"
	head := committedHead()
	start := time.Now()
	if err := a.Save(key, head); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(original); err != nil {
		t.Fatal(err)
	}
	if err := a.renew(t.Context(), key, "first", 1); err == nil {
		t.Fatal("disconnected renewal succeeded")
	}
	b.Expect(head)
	if err := b.Save(key, executionHead("second")); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("early takeover: %v", err)
	}
	awaitExpiry(t, b, head[0].Payload, start)
	if err := b.Save(key, executionHead("second")); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if elapsed < leaseDuration-time.Second || b.currentEpoch(key, "second") != 2 {
		t.Fatalf("unexpected takeover at %v", elapsed)
	}
	if id, err := b.Receipt(t.Context(), key, "request", "digest"); err != nil || id != "turn" {
		t.Fatalf("receipt after failover: %q %v", id, err)
	}
	a.db = open()
	if err := a.renew(t.Context(), key, "first", 1); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("stale renewal: %v", err)
	}
	if err := a.Save(key, nil); !errors.Is(err, ErrQueueReplaced) {
		t.Fatalf("late completion: %v", err)
	}
	if err := b.Save(key, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("takeover_ms=%d", elapsed.Milliseconds())
}
