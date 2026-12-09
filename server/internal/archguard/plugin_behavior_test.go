package archguard

import (
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestPluginImportBoundaries(t *testing.T) {
	m := manifest{Modules: map[string]module{
		"reference": {Paths: []string{"internal/reference/api", "internal/reference/store"}},
		"workspace": {Paths: []string{"internal/workspace/api"}},
	}}
	plugins := map[string]buildmanifest.Plugin{"reference": {CoreModules: []string{"reference"}}}
	for _, tt := range []struct {
		file, plugin, target string
		allowed              bool
	}{
		{"cmd/server/plugins_gen.go", "", pluginImportPrefix + "reference", true},
		{"internal/plugintest/registry_gen.go", "", pluginImportPrefix + "reference", true},
		{"cmd/server/main.go", "", pluginImportPrefix + "reference", false},
		{"cmd/server/plugins_gen.go", "", pluginImportPrefix + "reference/source/solo", false},
		{"plugins/reference/server/module.go", "reference", pluginImportPrefix + "reference/source/solo", true},
		{"plugins/reference/server/module.go", "reference", pluginImportPrefix + "other", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/reference/api", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/reference/store", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/workspace/api", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/plugin", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/plugin/other", false},
	} {
		if problem := m.pluginImportProblem(tt.file, tt.plugin, tt.plugin != "", tt.target, plugins); (problem == "") != tt.allowed {
			t.Errorf("%s imports %s: allowed=%v, got %q", tt.file, tt.target, tt.allowed, problem)
		}
	}
}
