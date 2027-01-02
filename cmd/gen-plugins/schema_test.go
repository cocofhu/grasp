package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestDistinctOwnersCanUseTheSameDirectoryName(t *testing.T) {
	source, err := renderTables([]buildmanifest.Plugin{
		{Name: "alpha", Schemas: []string{"plugins/alpha/records"}},
		{Name: "beta", Schemas: []string{"plugins/beta/records"}, Seeds: []string{"plugins/beta/records"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"schema0.Tables()", "schema1.Tables()", "schema1.Seed(db)"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("missing %s in generated schema", want)
		}
	}
}

func TestRepositoryTablesRemainVisibleOutsideSelectedProduct(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "architecture.json", `{"seams":{}}`)
	fixture(t, root, "profiles/minimal.yaml", "plugins: []\n")
	fixture(t, root, "plugins/example/plugin.yaml", "name: example\nversion: 1.0.0\ndescription: An optional schema.\nserver: true\nschemas: [plugins/example]\n")
	if err := run(root, "profiles/minimal.yaml", false); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"internal/databasetest/tables_gen.go":  true,
		"cmd/grasp/serverschema/tables_gen.go": false,
	} {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(data), "plugins/example/schema"); got != want {
			t.Errorf("schema import in %s = %v, want %v", path, got, want)
		}
	}
	fixture(t, root, "plugins/example/plugin.yaml", "name: example\nversion: 1.0.0\ndescription: Invalid ownership.\nserver: true\nschemas: [plugins/other]\n")
	if err := run(root, "profiles/minimal.yaml", false); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("unselected test provider claimed another plugin's tables: %v", err)
	}
}

func TestDrawerTablesFollowSourcePruning(t *testing.T) {
	root := t.TempDir()
	for _, plugin := range []string{"page-harness", "web"} {
		name := filepath.Join("plugins", plugin, "plugin.yaml")
		data, err := os.ReadFile(filepath.Join("../..", name))
		if err != nil {
			t.Fatal(err)
		}
		fixture(t, root, name, string(data))
	}
	check := func(want bool) {
		t.Helper()
		source, err := renderRepositoryTables(root)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(source), "plugins/page-harness/embed/schema"); got != want {
			t.Fatalf("drawer schema in repository fixture = %t, want %t", got, want)
		}
	}
	check(true)
	if err := os.RemoveAll(filepath.Join(root, "plugins/web")); err != nil {
		t.Fatal(err)
	}
	check(false)
}
