package archguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	seamFixtureModule   = "example.com/formatseam"
	seamFixtureProvider = "internal/formatter/uppercase"
	seamFixtureAPI      = "internal/formatter/api"
)

func seamFixtureRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("testdata/seam")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func loadSeamFixture(t *testing.T, root string) manifest {
	t.Helper()
	var m manifest
	if err := readManifest(os.DirFS(root), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func copySeamFixture(t *testing.T) (string, manifest) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(seamFixtureRoot(t))); err != nil {
		t.Fatal(err)
	}
	return root, loadSeamFixture(t, root)
}

func writeSeamFixture(t *testing.T, root, filename, source string) {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(filename))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
}

func inspectSeamFixture(t *testing.T, root string, m manifest) []finding {
	t.Helper()
	return inspect(t, root, m, nil, "./internal/...", "./cmd/...")
}

func TestSeamExample(t *testing.T) {
	root := seamFixtureRoot(t)
	assertFindings(t, inspectSeamFixture(t, root, loadSeamFixture(t, root)), nil)

	cmd := exec.CommandContext(t.Context(), "go", "test", "./...", "-count=1")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run formatter example contracts: %v\n%s", err, output)
	}
}

func TestSeamProviderDependencies(t *testing.T) {
	root, m := copySeamFixture(t)
	formatter := m.Modules["formatter"]
	formatter.Deps = append(formatter.Deps, "feature")
	m.Modules["formatter"] = formatter
	m.Modules["feature"] = module{
		Layer: "domain", Context: "Example", Summary: "Unrelated feature",
		Dir: "internal/feature",
	}
	m.Packages["internal/feature"] = "feature"
	writeSeamFixture(t, root, "internal/feature/text.go", `package feature
const Text = "feature"
`)
	const filename = seamFixtureProvider + "/forbidden.go"
	writeSeamFixture(t, root, filename, `package uppercase
import "`+seamFixtureModule+`/internal/feature"
var _ = feature.Text
`)
	assertFindings(t, inspectSeamFixture(t, root, m), []string{
		filename + ": seam formatter provider " + seamFixtureProvider + " cannot import internal/feature",
	})
}

func TestSeamProvidersCannotImportEachOther(t *testing.T) {
	root, m := copySeamFixture(t)
	definition, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(seamFixtureAPI+"/formatter.go")))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		dir := "internal/" + name
		entry := seam{Definition: dir + "/api", Providers: []string{dir + "/provider"}}
		m.Seams[name] = entry
		m.Packages[entry.Definition], m.Packages[entry.Providers[0]] = "platform", "platform"
		writeSeamFixture(t, root, entry.Definition+"/formatter.go", string(definition))
	}
	writeSeamFixture(t, root, "internal/second/provider/provider.go", `package provider
type Provider struct{}
`)
	const filename = "internal/first/provider/provider.go"
	writeSeamFixture(t, root, filename, `package provider
import "`+seamFixtureModule+`/internal/second/provider"
var _ = provider.Provider{}
`)
	assertFindings(t, inspectSeamFixture(t, root, m), []string{
		filename + ": seam first provider internal/first/provider cannot import internal/second/provider",
	})
}

func TestSeamImportAndRegistrationLocations(t *testing.T) {
	const apiImport = `import "` + seamFixtureModule + "/" + seamFixtureAPI + `"`
	const registration = `
	var registry api.Registry
	registry.Register(api.Uppercase, nil)
`
	const wrongImporter = "seam formatter provider " + seamFixtureProvider + " may only be imported by formatter or root"
	const wrongRegistrar = "seam formatter Registry.Register must be called from the composition root or formatter/module.go"
	const initRegistrar = "seam formatter Registry.Register is not allowed in init or package-level initialization"

	for _, fixture := range []struct {
		name     string
		filename string
		source   string
		problem  string
	}{
		{
			name: "composition_root", filename: "cmd/example/direct.go",
			source: `package main
import (
	"` + seamFixtureModule + "/" + seamFixtureAPI + `"
	"` + seamFixtureModule + "/" + seamFixtureProvider + `"
)
func directRegistry() {
	var registry api.Registry
	register := (*api.Registry).Register
	register(&registry, api.Uppercase, uppercase.Provider{})
}
`,
		},
		{
			name: "consumer_import", filename: "internal/consumer/direct.go",
			source: `package consumer
import "` + seamFixtureModule + "/" + seamFixtureProvider + `"
var _ = uppercase.Provider{}
`,
			problem: wrongImporter,
		},
		{
			name: "consumer_blank_import", filename: "internal/consumer/blank.go",
			source: `package consumer
import _ "` + seamFixtureModule + "/" + seamFixtureProvider + `"
`,
			problem: wrongImporter,
		},
		{
			name: "other_modules_module_file", filename: "internal/consumer/module.go",
			source:  "package consumer\n" + apiImport + "\nfunc register() {" + registration + "}\n",
			problem: wrongRegistrar,
		},
		{
			name: "owner_outside_module_file", filename: "internal/formatter/wiring.go",
			source:  "package formatter\n" + apiImport + "\nfunc register() {" + registration + "}\n",
			problem: wrongRegistrar,
		},
		{
			name: "root_init", filename: "cmd/example/init.go",
			source:  "package main\n" + apiImport + "\nfunc init() {" + registration + "}\n",
			problem: initRegistrar,
		},
		{
			name: "root_package_initializer", filename: "cmd/example/global.go",
			source:  "package main\n" + apiImport + "\nvar configured = func() bool {" + registration + "return true\n}()\n",
			problem: initRegistrar,
		},
		{
			name: "root_package_method_value", filename: "cmd/example/method.go",
			source:  "package main\n" + apiImport + "\nvar register = (*api.Registry).Register\n",
			problem: initRegistrar,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root, m := copySeamFixture(t)
			writeSeamFixture(t, root, fixture.filename, fixture.source)
			var want []string
			if fixture.problem != "" {
				want = []string{fixture.filename + ": " + fixture.problem}
			}
			assertFindings(t, inspectSeamFixture(t, root, m), want)
		})
	}
}

func TestSeamManifestPackagePaths(t *testing.T) {
	root := seamFixtureRoot(t)
	for _, fixture := range []struct {
		name       string
		definition string
		provider   string
		problem    string
	}{
		{
			name: "escaping_definition", definition: "../formatter/api", provider: seamFixtureProvider,
			problem: `definition "../formatter/api" must be a server-relative Go package directory`,
		},
		{
			name: "provider_wildcard", definition: seamFixtureAPI, provider: "internal/formatter/*",
			problem: `provider "internal/formatter/*" must be a server-relative Go package directory`,
		},
		{
			name: "provider_source_file", definition: seamFixtureAPI, provider: seamFixtureProvider + "/provider.go",
			problem: `provider package "internal/formatter/uppercase/provider.go" does not exist`,
		},
		{
			name: "missing_provider", definition: seamFixtureAPI, provider: "internal/formatter/missing",
			problem: `provider package "internal/formatter/missing" does not exist`,
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			m := loadSeamFixture(t, root)
			m.Seams["formatter"] = seam{Definition: fixture.definition, Providers: []string{fixture.provider}}
			assertFindings(t, inspectSeamFixture(t, root, m), []string{"architecture.json#seams.formatter: " + fixture.problem})
		})
	}
}

func TestSeamDefinitionRequiresOnePackageOwner(t *testing.T) {
	m := loadSeamFixture(t, seamFixtureRoot(t))
	for _, owners := range [][]string{nil, {"formatter", "consumer"}} {
		_, _, got := m.seamRoles(map[string]seamPackage{
			seamFixtureAPI:      {dir: seamFixtureAPI, owners: owners},
			seamFixtureProvider: {dir: seamFixtureProvider, owners: []string{"formatter"}},
		})
		assertFindings(t, got, []string{
			`architecture.json#seams.formatter: definition package "internal/formatter/api" must belong to exactly one module`,
		})
	}
}

func TestSeamProviderCannotBeListedTwice(t *testing.T) {
	root := seamFixtureRoot(t)
	m := loadSeamFixture(t, root)
	entry := m.Seams["formatter"]
	entry.Providers = append(entry.Providers, seamFixtureProvider)
	m.Seams["formatter"] = entry
	assertFindings(t, inspectSeamFixture(t, root, m), []string{
		`architecture.json#seams.formatter: provider package "internal/formatter/uppercase" is already registered by seam formatter`,
	})
}
