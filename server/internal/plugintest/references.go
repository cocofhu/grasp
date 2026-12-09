package plugintest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/plugin"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// Host loads the default plugin selection.
func Host(t testing.TB) *plugin.Host {
	t.Helper()
	host, err := plugin.Load(Plugins()...)
	if err != nil {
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
func UseReferences(t testing.TB, owners ...ReferenceOwner) {
	t.Helper()
	parts := make([]refapi.Bindings, len(owners))
	for i, owner := range owners {
		parts[i] = owner.ReferenceBindings()
	}
	module := References(t, parts...)
	for _, owner := range owners {
		owner.UseReferences(module)
	}
}

// References builds the reference service of the default plugin selection
// from the operations supplied by the services under test.
func References(t testing.TB, owners ...refapi.Bindings) refapi.Module {
	t.Helper()
	bindings, err := refapi.MergeBindings(owners...)
	if err != nil {
		t.Fatal(err)
	}
	return refapi.Bind(Host(t), bindings)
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
