package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestDistinctOwnersCanUseTheSameDirectoryName(t *testing.T) {
	source, err := renderTables([]buildmanifest.Plugin{
		{Name: "alpha", Schemas: []string{"plugins/alpha/records"}},
		{Name: "beta", Schemas: []string{"plugins/beta/records"}, Seeds: []string{"plugins/beta/records"}, TenantProvider: "plugins/beta/records"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"schema0.Tables()", "schema1.Tables()", "schema1.SeedInstallation(db)", "schema1.TenantID(db)"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("missing %s in generated schema", want)
		}
	}
}

func TestProductIDIncludesPageHarness(t *testing.T) {
	id := func(plugins ...buildmanifest.Plugin) string {
		t.Helper()
		result, err := productID(plugins, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	old := buildmanifest.Plugin{Name: "http", Version: "1.0.0"}
	http := buildmanifest.Plugin{Name: "http", Version: "1.1.0"}
	picker := buildmanifest.Plugin{Name: "page-harness", Version: "1.0.0", Routes: []string{"GET /preview-pick.js"}}
	existing := id(http, picker)
	if existing == id(old) || existing == id(http) {
		t.Fatal("plugin selection was ignored")
	}
	changed := picker
	changed.Version = "1.0.1"
	if id(http, changed) == existing {
		t.Fatal("picker version was ignored")
	}
	changed = picker
	changed.Routes = []string{"GET /different.js"}
	if id(http, changed) == existing {
		t.Fatal("picker contract was ignored")
	}
	http.Version = "1.2.0"
	if id(http, picker) == existing {
		t.Fatal("HTTP version was ignored")
	}
}

func TestProductID(t *testing.T) {
	id := func(p buildmanifest.Plugin, tools ...string) string {
		t.Helper()
		result, err := productID([]buildmanifest.Plugin{p}, tools)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	p := buildmanifest.Plugin{Name: "agent", Version: "1"}
	base := id(p)
	p.Description = "new copy"
	if base != id(p) || len(base) != 64 {
		t.Fatal("unstable contract")
	}
	if base == id(p, "new-tool") {
		t.Fatal("coding tool was ignored")
	}
	var all []string
	for _, backend := range clicatalog.Backends() {
		all = append(all, string(backend))
	}
	if id(p, all...) != base || id(p, []string{}...) == base {
		t.Fatal("explicit full selection should match the default, empty selection should not")
	}
	both := id(p, "codex", "opencode")
	if both != id(p, "opencode", "codex") || both == id(p, "codex") {
		t.Fatal("coding tool contract must depend on membership only")
	}
	p.Parts = []string{"new-source"}
	if base == id(p) {
		t.Fatal("optional source was ignored")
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
