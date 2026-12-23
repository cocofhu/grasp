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
	beta.Tables = []string{"ForeignRow", "ForeignLog"}
	m.Modules["beta"] = beta
	tables := []tableInfo{
		{name: "ForeignRow", sql: "foreign_rows", typeID: basePath + ".ForeignRow"},
		{name: "ForeignLog", sql: "foreign_logs", typeID: basePath + ".ForeignLog"},
	}
	got := inspect(t, root, m, tables, "./internal/...")
	want := []string{
		"internal/base/model.go: module foundation uses table ForeignLog owned by beta; go through that module's API [tables: foundation -> ForeignLog]",
		"internal/services/alpha.go: declare dependency alpha -> beta in architecture.json",
		"internal/services/alpha.go: declare dependency alpha -> flow in architecture.json",
		"internal/services/alpha.go: module alpha (domain) uses flow (app); move the orchestration to the higher layer [layers: alpha -> flow]",
		"internal/services/alpha.go: module alpha uses table ForeignLog owned by beta; go through that module's API [tables: alpha -> ForeignLog]",
		"internal/services/alpha.go: module alpha uses table ForeignRow owned by beta; go through that module's API [tables: alpha -> ForeignRow]",
		"architecture.json: domain modules form a cycle; break dependencies among left, right [cycles: cycle: left, right]",
	}
	assertFindings(t, got, want)
}

func TestManifestPathPriorities(t *testing.T) {
	fsys := fstest.MapFS{
		"internal/services/conversation_extra.go":    &fstest.MapFile{},
		"internal/services/conversation_turn.go":     &fstest.MapFile{},
		"internal/services/conversation_turn_old.go": &fstest.MapFile{},
		"internal/stray/file.go":                     &fstest.MapFile{},
	}
	files, err := inventory(fsys)
	if err != nil {
		t.Fatal(err)
	}
	mod := func(patterns ...string) module {
		return module{Layer: "domain", Context: "Fixture", Summary: "Sample", Paths: patterns}
	}
	m := manifest{Layers: layers, UnitsOfWork: []string{}, Modules: map[string]module{
		"broad":   mod("internal/services", "internal/services/conversation*.go"),
		"exact":   mod("internal/services/conversation_turn.go"),
		"invalid": mod("internal/stray/*.go"),
		"narrow":  mod("internal/services/conversation_turn*.go"),
		"tie":     mod("internal/services/conversation_tur?.go"),
	}}
	owners, got := m.resolve(fsys, files, nil)
	if owners.files["internal/services/conversation_turn.go"] != "exact" {
		t.Error("an exact file must win over a wildcard and a directory")
	}
	if owners.files["internal/services/conversation_extra.go"] != "broad" ||
		owners.files["internal/services/conversation_turn_old.go"] != "narrow" {
		t.Error("the longest matching wildcard must win")
	}
	assertFindings(t, got, []string{
		"internal/stray/file.go: assign this file to one module in architecture.json",
		"architecture.json#invalid: wildcard \"internal/stray/*.go\" is allowed only for Go files under internal/services",
	})

	delete(m.Modules, "exact")
	modTie := m.Modules["tie"]
	modTie.Paths = []string{"internal/services/conversation_?urn*.go"}
	m.Modules["tie"] = modTie
	_, got = m.resolve(fsys, files, nil)
	assertFindings(t, got, []string{
		"internal/services/conversation_turn.go: paths \"internal/services/conversation_turn*.go\" (narrow) and \"internal/services/conversation_?urn*.go\" (tie) have equal precedence; choose one owner",
		"internal/services/conversation_turn_old.go: paths \"internal/services/conversation_turn*.go\" (narrow) and \"internal/services/conversation_?urn*.go\" (tie) have equal precedence; choose one owner",
		"internal/stray/file.go: assign this file to one module in architecture.json",
		"architecture.json#invalid: wildcard \"internal/stray/*.go\" is allowed only for Go files under internal/services",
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
