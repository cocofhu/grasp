package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestRejectSharedInternalPackage(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "plugins/example/plugin.yaml", "name: example\nversion: 1.0.0\ndescription: A test plugin.\nshared: [internal/ref/api]\nserver: true\n")
	if _, err := buildmanifest.ReadPlugin(root, "example"); err == nil || !strings.Contains(err.Error(), "shared package") {
		t.Fatalf("private package accepted as shared: %v", err)
	}
}

func TestManifestSelectsRegistryInOrder(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "architecture.json", `{"modules":{"reference":{"dir":"kernel/ref"}},"seams":{"reference-sources":{}}}`)
	fixture(t, root, "profiles/full.yaml", "plugins: [web, second, first]\ncodingTools: [codex]\n")
	fixture(t, root, "profiles/minimal.yaml", "plugins: []\n")
	featureSource(t, root, "web", "", "")
	fixture(t, root, "plugins/web/plugin.yaml", "name: web\nversion: 1.0.0\ndescription: Web host.\nserver: true\nweb: true\n")
	for _, name := range []string{"first", "second"} {
		fixture(t, root, "plugins/"+name+"/web/plugin.ts", "export default {}")
		featureSource(t, root, name, "", "")
		fixture(t, root, "plugins/"+name+"/plugin.yaml", "name: "+name+"\nversion: 1.0.0\ndescription: A test plugin.\nshared: [kernel/ref/api]\nprovides: [reference-sources]\nserver: true\nweb: true\nextension: true\n")
	}
	if err := run(root, "", false); err != nil {
		t.Fatal(err)
	}
	if err := run(root, "", true); err != nil {
		t.Fatal(err)
	}
	assertSelection := func(want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, "web/src/plugins/selection.generated.ts"))
		if err != nil || !strings.Contains(string(data), "new Set([\n"+want+"])") {
			t.Fatalf("unexpected Web selection: %v\n%s", err, data)
		}
	}
	assertSelection("  'web',\n  'second',\n  'first',\n")
	for _, path := range []string{"cmd/grasp/plugins_gen.go", "internal/plugintest/registry_gen.go", "web/src/plugins/registry.generated.ts"} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		separator := "func "
		if strings.HasSuffix(path, ".ts") {
			separator = "const registry"
		}
		_, registrations, _ := strings.Cut(string(got), separator)
		first, second := strings.Index(registrations, "feature_first"), strings.Index(registrations, "feature_second")
		if second < 0 || first <= second {
			t.Errorf("%s did not preserve plugin order:\n%s", path, got)
		}
	}
	if err := run(root, "profiles/minimal.yaml", true); err == nil {
		t.Fatal("expected drift when switching manifests")
	}
	if err := run(root, filepath.Join(root, "profiles/minimal.yaml"), false); err != nil {
		t.Fatal(err)
	}
	assertSelection("")
	for _, path := range []string{"cmd/grasp/plugins_gen.go", "internal/plugintest/registry_gen.go", "web/src/plugins/registry.generated.ts"} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || strings.Contains(string(got), "feature_") {
			t.Errorf("minimal %s contains plugin code: %s (%v)", path, got, err)
		}
	}
}

func TestRejectsInvalidManifest(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "architecture.json", `{"seams":{}}`)
	id := strings.Repeat("a", 64)
	for _, tt := range []struct{ document, diagnostic string }{
		{"plugins: []\ndataID: bad\n", "invalid or duplicate data ID"},
		{"plugins: []\ncompatibleDataIDs: [" + id + "]\n", "invalid or duplicate data ID"},
		{"plugins: []\ndataID: " + id + "\ncompatibleDataIDs: [" + id + "]\n", "invalid or duplicate data ID"},
		{"plugins: [reference, reference]\n", "duplicate plugin name"},
		{"plugins: [../reference]\n", "invalid or duplicate plugin name"},
		{"plugins: [missing]\n", "plugin.yaml"},
		{"plugins: []\nunknown: true\n", "field unknown"},
	} {
		fixture(t, root, "profiles/full.yaml", tt.document)
		if err := run(root, "", false); err == nil || !strings.Contains(err.Error(), tt.diagnostic) {
			t.Errorf("run with %q: %v", tt.document, err)
		}
	}
}

func fixture(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
