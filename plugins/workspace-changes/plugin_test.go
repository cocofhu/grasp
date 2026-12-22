package changes

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	"github.com/cocofhu/grasp/kernel/registry"
)

func TestPluginEnablesWorkspaceChanges(t *testing.T) {
	if _, err := registry.Load(Plugin()); err == nil {
		t.Fatal("missing owners accepted")
	}
	host := registry.NewHost()
	if _, ok := capture.Observers.Get(host); ok {
		t.Fatal("unregistered observers")
	}
	if err := capture.Workspace.Provide(host, capture.Inputs{DB: databasetest.TemporarySQLite(t), LockSpace: func(*gorm.DB, string) error { return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := host.Load(Plugin()); err != nil {
		t.Fatal(err)
	}
	hooks, ok := capture.Observers.Get(host)
	if !ok || hooks.Bind == nil || hooks.Retire == nil || hooks.Reader == nil {
		t.Fatal("missing workspace hooks")
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
