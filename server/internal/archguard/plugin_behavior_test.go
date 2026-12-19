package archguard

import (
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestPluginImportBoundaries(t *testing.T) {
	m := manifest{
		Modules: map[string]module{
			"reference":    {Paths: []string{"internal/reference/api", "internal/reference/store"}},
			"installation": {Paths: []string{"internal/installation/api"}},
			"tools":        {Paths: []string{"internal/tools", "internal/tools/registry/api"}},
		},
		Seams: map[string]seam{"tools": {Definition: "internal/tools/registry/api"}},
	}
	plugins := map[string]buildmanifest.Plugin{"reference": {CoreModules: []string{"reference"}, Provides: []string{"tools"}}}
	for _, tt := range []struct {
		file, plugin, target string
		allowed              bool
	}{
		{"cmd/server/plugins_gen.go", "", pluginImportPrefix + "reference", true},
		{"internal/plugintest/registry_gen.go", "", pluginImportPrefix + "reference", true},
		{"cmd/server/main.go", "", pluginImportPrefix + "reference", false},
		{"cmd/server/plugins_gen.go", "", pluginImportPrefix + "reference/source/conversation", false},
		{"plugins/reference/server/module.go", "reference", pluginImportPrefix + "reference/source/conversation", true},
		{"plugins/reference/server/module.go", "reference", pluginImportPrefix + "other", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/reference/api", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/reference/store", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/installation/api", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/plugin", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/plugin/other", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/apperr", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/lang", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/prompts", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/conversationwire", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/prompts/locales", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/models", false},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/tools/registry/api", true},
		{"plugins/reference/server/module.go", "reference", coreImportPrefix + "internal/tools", false},
	} {
		if problem := m.pluginImportProblem(tt.file, tt.plugin, tt.plugin != "", tt.target, plugins); (problem == "") != tt.allowed {
			t.Errorf("%s imports %s: allowed=%v, got %q", tt.file, tt.target, tt.allowed, problem)
		}
	}
}

func TestPluginDeclaresOnlyUsedCoreModules(t *testing.T) {
	m := manifest{Modules: map[string]module{
		"reference":    {Paths: []string{"internal/reference", "internal/reference/api"}},
		"installation": {Paths: []string{"internal/installation/api"}},
	}}
	plugins := map[string]buildmanifest.Plugin{"reference": {CoreModules: []string{"reference", "installation"}}}
	used := map[string]map[string]bool{"reference": {"internal/reference/api": true, "internal/plugin": true}}
	assertFindings(t, m.unusedPluginModules(plugins, used), []string{
		"plugins/reference/plugin.yaml: plugin reference declares core module installation but imports none of its api packages; remove it from coreModules",
	})
	used["reference"]["internal/installation/api"] = true
	assertFindings(t, m.unusedPluginModules(plugins, used), nil)
}
