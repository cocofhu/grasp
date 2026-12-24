package resident

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	identityconfig "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestPeerIdlePolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	node := func() (*SandboxService, *installation.SettingsService) {
		db, e := databasetest.OpenSQLiteTest(path)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		s := NewSandboxService(sandboxtest.ResidentStores(db), nil, nil, nil, SandboxOptions{Max: 3}, ledgertest.Writer(db))
		c := installation.NewSettingsService(db, nil, func() *identityconfig.Config { return &identityconfig.Config{IdleTTLMinutes: 5, MaxSandboxes: 3} })
		c.Bind(s)
		return s, c
	}
	a, settings := node()
	b, other := node()
	if _, e := settings.UpdateWithBrand(map[string]int{installationapi.KeySandboxIdleTTLMin: 60}, installationapi.BrandPatch{}); e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	row := &sandboxrecord.Resident{ID: 1, CreatedAt: now.Add(-10 * time.Minute)}
	effective := other.Value(installationapi.KeySandboxIdleTTLMin)
	if effective != 60 || a.idleDue(row, now) || b.idleDue(row, now) {
		t.Fatal("peer treats an idle sandbox as due before configured time")
	}
	if _, err := other.UpdateWithBrand(map[string]int{installationapi.KeySandboxIdleTTLMin: 5}, installationapi.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	if !a.idleDue(row, now) || !b.idleDue(row, now) {
		t.Fatal("shorter idle policy did not propagate")
	}
}
