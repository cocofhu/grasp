package archguard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestArchitectureSample(t *testing.T) {
	root, err := filepath.Abs("testdata/project")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := readManifest(os.DirFS(root), &m); err != nil {
		t.Fatal(err)
	}
	const basePath = "github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/base"
	beta := m.Modules["beta"]
	beta.Tables = []string{"ForeignRow", "ForeignLog", "Conversation", "DriverRow", "ProtectedRow", "ChatPendingTurn"}
	m.Modules["beta"] = beta
	tables := []tableInfo{
		{name: "ForeignRow", sql: "foreign_rows", typeID: basePath + ".ForeignRow"},
		{name: "ForeignLog", sql: "foreign_logs", typeID: basePath + ".ForeignLog"},
		{name: "Conversation", sql: "conversations", typeID: basePath + ".Conversation"},
		{name: "DriverRow", sql: "driver_rows", typeID: basePath + ".DriverRow"},
		{name: "ProtectedRow", sql: "protected_rows", typeID: basePath + ".ProtectedRow"},
		{name: "ChatPendingTurn", sql: "chat_pending_turns", typeID: basePath + ".ChatPendingTurn"},
	}
	got := inspect(t, root, m, tables, "./internal/...")
	want := []string{
		"internal/base/model.go: module foundation uses table ForeignLog owned by beta; go through that module's API [tables: foundation -> ForeignLog]",
		"internal/alpha/alpha.go: declare dependency alpha -> beta in architecture.json",
		"internal/alpha/alpha.go: declare dependency alpha -> flow in architecture.json",
		"internal/alpha/alpha.go: module alpha (domain) uses flow (app); move the orchestration to the higher layer [layers: alpha -> flow]",
		"internal/alpha/alpha.go: module alpha uses table ForeignLog owned by beta; go through that module's API [tables: alpha -> ForeignLog]",
		"internal/alpha/alpha.go: module alpha uses table ForeignRow owned by beta; go through that module's API [tables: alpha -> ForeignRow]",
		"internal/flow/queries.go: module flow uses table ForeignRow owned by beta; go through that module's API [tables: flow -> ForeignRow]",
		"internal/flow/queries.go: module flow uses table ForeignLog owned by beta; go through that module's API [tables: flow -> ForeignLog]",
		"internal/flow/queries.go: module flow uses table Conversation owned by beta; go through that module's API [tables: flow -> Conversation]",
		"internal/flow/queries.go: module flow uses table ChatPendingTurn owned by beta; go through that module's API [tables: flow -> ChatPendingTurn]",
		"internal/flow/queries.go: module flow uses table DriverRow owned by beta; go through that module's API [tables: flow -> DriverRow]",
		"architecture.json: domain modules form a cycle; break dependencies among left, right [cycles: cycle: left, right]",
	}
	assertFindings(t, got, want)
}

func TestManifestRequiresOwnedPackageDirectories(t *testing.T) {
	fsys := fstest.MapFS{
		"internal/feature/api/entry.go": {},
		"internal/other/file.go":        {},
	}
	files, err := inventory(fsys)
	if err != nil {
		t.Fatal(err)
	}
	m := manifest{
		Layers: layers, UnitsOfWork: []string{},
		Modules: map[string]module{
			"feature": {Layer: "domain", Context: "Fixture", Summary: "Sample", Dir: "internal/feature"},
		},
		Packages: map[string]string{
			"internal/feature":       "feature",
			"internal/other/file.go": "feature",
			"internal/missing":       "feature",
		},
	}
	owners, got := m.resolve(fsys, files, nil)
	if owners.files["internal/feature/api/entry.go"] != "feature" {
		t.Error("a nested API must inherit its module")
	}
	assertFindings(t, got, []string{
		"internal/other/file.go: assign this package to one module in architecture.json",
		`architecture.json#feature: package directory "internal/other/file.go" does not exist`,
		`architecture.json#feature: package directory "internal/missing" does not exist`,
	})
}

func TestManifestRoutePrefixes(t *testing.T) {
	mod := func(prefixes ...string) module {
		return module{Layer: "domain", Context: "Fixture", Summary: "Sample", Routes: prefixes}
	}
	m := manifest{Layers: layers, UnitsOfWork: []string{}, Modules: map[string]module{
		"session": mod("/", "/api/sessions", "/api/sessions/:id/artifacts", "/api/sessions/:id/artifacts",
			"/api/search/:term/*rest", "/api/search/:term/*rest/invalid", "/file-:ext", "/./"),
		"store": mod("/api/sessions/:sessionID", "/api/sessions/:sessionID/artifacts", "/api/sessions/:id/?page",
			"api/sessions", "/api/*"),
	}}
	_, got := m.resolve(fstest.MapFS{}, nil, nil)
	want := []string{
		`architecture.json#session: catch-all in route prefix "/api/search/:term/*rest/invalid" must be its last segment`,
		`architecture.json#session: invalid route prefix "/./", use an absolute Gin path`,
		`architecture.json#session: route prefix "/api/sessions/:id/artifacts" duplicates a prefix in session`,
		`architecture.json#store: invalid route parameter in "/api/*"`,
		`architecture.json#store: invalid route prefix "/api/sessions/:id/?page", use an absolute Gin path`,
		`architecture.json#store: invalid route prefix "api/sessions", use an absolute Gin path`,
		`architecture.json#store: route prefix "/api/sessions/:sessionID/artifacts" duplicates a prefix in session`,
	}
	assertFindings(t, got, want)
}

func TestPackageSizeRatchetAndStaleEntries(t *testing.T) {
	sources := []sourceFile{
		{path: "internal/large/a.go", lines: 4000},
		{path: "internal/large/b.go", lines: 2300},
		{path: "internal/small/a.go", lines: 6000},
	}
	allowlist := map[string]string{
		"internal/large": "6200: an existing package, tracked by #1472",
		"internal/small": "7000: an obsolete entry",
	}
	got, counts := applyAllowlist(packageSizes(sources), allowlist)
	assertFindings(t, got, []string{
		"allowlist.json: entry \"internal/small\" matches no finding; remove it",
		"internal/large: 6300 non-test lines exceeds the 6000-line budget; put new code in a module package; recorded cap is 6200 [package lines: internal/large]",
	})
	if counts[lineRule] != 1 {
		t.Errorf("counted %d package cap entries, want 1", counts[lineRule])
	}
	allowlist["internal/large"] = "6300: an existing package, tracked by #1472"
	delete(allowlist, "internal/small")
	got, _ = applyAllowlist(packageSizes(sources), allowlist)
	assertFindings(t, got, nil)
}

func assertFindings(t *testing.T, got []finding, want []string) {
	t.Helper()
	var messages []string
	for _, f := range got {
		messages = append(messages, f.String())
	}
	slices.Sort(messages)
	slices.Sort(want)
	if !slices.Equal(messages, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(messages, "\n"), strings.Join(want, "\n"))
	}
}
