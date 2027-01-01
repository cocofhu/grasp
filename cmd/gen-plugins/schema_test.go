package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestDistinctOwnersCanUseTheSameDirectoryName(t *testing.T) {
	source, err := renderTables([]buildmanifest.Plugin{
		{Name: "alpha", Schemas: []string{"plugins/alpha/records"}},
		{Name: "beta", Schemas: []string{"plugins/beta/records"}, Seeds: []string{"plugins/beta/records"}, TenantProvider: "plugins/beta/records"},
	}, buildmanifest.Selection{})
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
	p.Parts, p.Routes, p.Provides, p.Tools = []string{}, []string{}, []string{}, []buildmanifest.Tool{}
	if id(p) != base {
		t.Fatal("empty capability declarations changed the product ID")
	}
	both := id(p, "codex", "opencode")
	if both != id(p, "opencode", "codex") || both == id(p, "codex") {
		t.Fatal("coding tool contract must depend on membership only")
	}
	p.Routes = []string{"POST /items", "GET /items/:id"}
	routes := slices.Clone(p.Routes)
	initial := id(p)
	if !slices.Equal(p.Routes, routes) {
		t.Fatal("computing product ID mutated the route declaration")
	}
	slices.Reverse(p.Routes)
	if initial != id(p) {
		t.Fatal("reordering routes changed product ID")
	}
	p.Routes = nil
	p.Parts = []string{"new-source"}
	if base == id(p) {
		t.Fatal("optional source was ignored")
	}
	p.Parts = append(p.Parts, "another-source")
	ordered := id(p)
	slices.Reverse(p.Parts)
	if id(p) == ordered {
		t.Fatal("source order was ignored")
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

func TestProfileDataIDsAreIsolated(t *testing.T) {
	owners := make(map[string]string)
	for _, name := range []string{"full", "minimal", "development", "headless", "diagrams"} {
		selection, err := buildmanifest.Read("../..", "profiles/"+name+".yaml")
		if err != nil {
			t.Fatal(err)
		}
		if selection.DataID == "" {
			t.Fatalf("%s is missing its data ID", name)
		}
		for _, id := range append([]string{selection.DataID}, selection.CompatibleDataIDs...) {
			if previous, found := owners[id]; found {
				t.Fatalf("%s and %s share data ID %s", previous, name, id)
			}
			owners[id] = name
		}
	}
}

func TestRouteChangesReopenInstalledData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "product.db")
	open := func(plugin buildmanifest.Plugin) error {
		t.Helper()
		id, err := dataContractID([]buildmanifest.Plugin{plugin}, "")
		if err != nil {
			t.Fatal(err)
		}
		schema := database.NewSchema(id, nil, func(*gorm.DB) error { return nil },
			func(*gorm.DB) (string, error) { return "installed", nil })
		db, err := schema.Open(databasetest.SQLite(path))
		if err != nil {
			return err
		}
		return database.Close(db)
	}
	plugin := buildmanifest.Plugin{Name: "sample", Version: "1", Routes: []string{"POST /items", "GET /items/:id"}}
	if err := open(plugin); err != nil {
		t.Fatal(err)
	}
	plugin.Version = "2"
	plugin.Routes = []string{"GET /items/:id", "PATCH /items/:id"}
	if err := open(plugin); err != nil {
		t.Fatalf("route changes blocked reopening: %v", err)
	}
	plugin.Name = "another"
	if err := open(plugin); err == nil || !strings.Contains(err.Error(), "installed data contract differs") {
		t.Fatalf("unexpected result opening a different custom selection: %v", err)
	}
}
