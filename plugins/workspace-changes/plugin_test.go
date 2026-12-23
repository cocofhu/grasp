package changes

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
)

func TestPluginEnablesWorkspaceChanges(t *testing.T) {
	if _, err := registry.Register(registry.NewHost(), "workspace-changes", Inputs{}, Register); err == nil {
		t.Fatal("missing owners accepted")
	}
	host := registry.NewConfiguredHost(func(name string, dest any) error {
		opts := dest.(*Config)
		if name != "workspace-changes" || opts.CleanupInterval != time.Minute {
			t.Fatal(name, opts)
		}
		opts.CleanupInterval = time.Hour
		return nil
	})
	if _, ok := capture.Observers.Get(host); ok {
		t.Fatal("unregistered observers")
	}
	input := Inputs{DB: databasetest.TemporarySQLite(t), LockSpace: func(*gorm.DB, string) error { return nil }}
	if _, err := registry.Register(registry.NewHost(), "workspace-changes", input, Register); err == nil {
		t.Fatal("missing membership reader")
	}
	input.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) { return nil, nil }
	out, err := registry.Register(host, "workspace-changes", input, Register)
	if err != nil {
		t.Fatal(err)
	}
	hooks := out.Observers
	if hooks == nil || hooks.Bind == nil || hooks.Retire == nil || hooks.Reader == nil {
		t.Fatal("missing workspace hooks")
	}
	if err := host.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	invalid := registry.NewConfiguredHost(func(_ string, dest any) error { dest.(*Config).CleanupInterval = 0; return nil })
	if _, err := registry.Register(invalid, "workspace-changes", input, Register); err == nil {
		t.Fatal("accepted invalid cleanup interval")
	}
}
