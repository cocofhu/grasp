package plugintest

import (
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/plugin"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// Host provides the core capabilities from db, as the composition root does,
// and loads the default plugin selection.
func Host(t testing.TB, db *gorm.DB) *plugin.Host {
	t.Helper()
	host := plugin.NewHost()
	if err := artifactapi.References.Provide(host, artifact.References(db)); err != nil {
		t.Fatal(err)
	}
	if err := host.Load(Plugins()...); err != nil {
		t.Fatal(err)
	}
	return host
}

// ReferenceOwner is a service that supplies reference operations and uses the
// shared reference service.
type ReferenceOwner interface {
	ReferenceBindings() refapi.Bindings
	UseReferences(refapi.Module)
}

// UseReferences gives the owners one reference service built from all of
// their operations, as the composition root does.
func UseReferences(t testing.TB, db *gorm.DB, owners ...ReferenceOwner) {
	t.Helper()
	parts := make([]refapi.Bindings, len(owners))
	for i, owner := range owners {
		parts[i] = owner.ReferenceBindings()
	}
	module := References(t, db, parts...)
	for _, owner := range owners {
		owner.UseReferences(module)
	}
}

// References builds the reference service of the default plugin selection
// from the operations supplied by the services under test.
func References(t testing.TB, db *gorm.DB, owners ...refapi.Bindings) refapi.Module {
	t.Helper()
	bindings, err := refapi.MergeBindings(owners...)
	if err != nil {
		t.Fatal(err)
	}
	return refapi.Bind(Host(t, db), bindings)
}

// Requires skips the test when the named plugin is not in this build's selection.
func Requires(t testing.TB, name string) {
	t.Helper()
	for _, p := range Plugins() {
		if p.Name() == name {
			return
		}
	}
	t.Skipf("plugin %s is not selected in this build", name)
}
