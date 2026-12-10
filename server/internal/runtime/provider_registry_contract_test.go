package runtime

import (
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
)

func TestProviderRegistryKeepsBackendInstances(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	root := t.TempDir()
	registry := NewProviderRegistry(host, Options{InstallationID: testInstallationID, ProfilesRoot: root})
	backends := []clicatalog.Backend{clicatalog.BackendCursor, clicatalog.BackendClaudeCode, clicatalog.BackendCodeBuddy, clicatalog.BackendTrae, clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness, clicatalog.BackendKimiCode}
	if len(registry.providers) != len(backends) {
		t.Fatalf("registered backends = %d, want %d", len(registry.providers), len(backends))
	}
	managers := make(map[sandboxManager]clicatalog.Backend, len(backends))
	for _, name := range backends {
		t.Run(string(name), func(t *testing.T) {
			writeProfileInto(t, root, "adapter", fmt.Sprintf(`{"inheritModel":false,"acpBackend":%q}`, name))
			first, err := registry.providerFor(reqFor("adapter"))
			if err != nil {
				t.Fatal(err)
			}
			provider, ok := first.(*acpProvider)
			if !ok || provider == nil || provider.backend != name || provider.Name() != string(name) {
				t.Fatalf("profile selected %T for %s", first, name)
			}
			if provider.host != host || provider.opts.InstallationID != testInstallationID || provider.shared != processSharedSandboxes {
				t.Fatal("provider lost the shared host, installation, or workspace state")
			}
			if provider.mgr == nil {
				t.Fatal("provider has no sandbox manager")
			}
			if previous, exists := managers[provider.mgr]; exists {
				t.Fatalf("backends %s and %s share a manager", previous, name)
			}
			managers[provider.mgr] = name
			second, err := registry.providerFor(reqFor("adapter"))
			if err != nil || second != first {
				t.Fatalf("same profile did not reuse the provider for %s: %v", name, err)
			}
		})
	}
}
