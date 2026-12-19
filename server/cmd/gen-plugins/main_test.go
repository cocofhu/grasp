package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestSelectsRegistryInOrder(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "server/modules/reference.json", `{}`)
	fixture(t, root, "server/architecture.json", `{"seams":{"reference-sources":{}}}`)
	fixture(t, root, "plugins.yaml", "plugins: [second, first]\ncodingTools: [codex]\n")
	fixture(t, root, "plugins.minimal.yaml", "plugins: []\n")
	for _, name := range []string{"first", "second"} {
		fixture(t, root, "plugins/"+name+"/plugin.yaml", "name: "+name+"\nversion: 1.0.0\ndescription: A test plugin.\ncoreModules: [reference]\nprovides: [reference-sources]\nserver: true\nweb: true\n")
	}
	if err := run(root, "", false); err != nil {
		t.Fatal(err)
	}
	if err := run(root, "", true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"server/cmd/server/plugins_gen.go", "server/internal/plugintest/registry_gen.go", "web/src/plugins/registry.generated.ts"} {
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
	if err := run(root, "plugins.minimal.yaml", true); err == nil {
		t.Fatal("expected drift when switching manifests")
	}
	if err := run(root, filepath.Join(root, "plugins.minimal.yaml"), false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"server/cmd/server/plugins_gen.go", "server/internal/plugintest/registry_gen.go", "web/src/plugins/registry.generated.ts"} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || strings.Contains(string(got), "feature_") {
			t.Errorf("minimal %s contains plugin code: %s (%v)", path, got, err)
		}
	}
}

func TestRejectsUnrecognizedAndRepeatedPlugin(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "server/modules/reference.json", `{}`)
	fixture(t, root, "server/architecture.json", `{"seams":{}}`)
	for _, tt := range []struct{ document, diagnostic string }{
		{"plugins: [reference, reference]\n", "duplicate plugin name"},
		{"plugins: [../reference]\n", "invalid or duplicate plugin name"},
		{"plugins: [missing]\n", "plugin.yaml"},
		{"plugins: []\nunknown: true\n", "field unknown"},
	} {
		fixture(t, root, "plugins.yaml", tt.document)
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
