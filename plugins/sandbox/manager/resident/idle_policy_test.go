package resident

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestStartupIdleTTLAroundRollout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	node := func(ttl time.Duration) *SandboxService {
		db, e := databasetest.OpenSQLiteTest(path)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		return NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, SandboxOptions{Max: 3, IdleTTL: ttl}, ledgertest.Writer(db))
	}
	original := node(time.Hour)
	replacement := node(5 * time.Minute)
	now := time.Now()
	row := &sandboxrecord.Resident{ID: 1, CreatedAt: now.Add(-10 * time.Minute)}
	if original.idleDue(row, now) || !replacement.idleDue(row, now) {
		t.Fatal("replicas must each use their own configured idle TTL")
	}
}
