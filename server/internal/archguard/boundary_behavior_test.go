package archguard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBoundaryRules(t *testing.T) {
	root, err := filepath.Abs("testdata/boundaries")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := readJSON(os.DirFS(root), "modules.json", &m); err != nil {
		t.Fatal(err)
	}
	got := inspect(t, root, m, nil, "./internal/...")
	assertFindings(t, got, []string{
		"internal/caller/caller.go: calls database.Handle.Connection, which ignores the caller's transaction; use Handle.For(ctx) [raw connections: connection: internal/caller/caller.go]",
		"internal/caller/caller.go: internal/caller (caller) uses internal/store of module store outside its api package; call that module's api [api imports: api: internal/caller -> internal/store]",
		"modules.json: app modules form a cycle; break dependencies among one, two [cycles: app cycle: one, two]",
		"modules.json: module idle declares dependency store but does not use it; remove it",
	})

	allowlist := map[string]string{
		"api: internal/caller -> internal/store": "Existing caller; tracked by #1653.",
		"connection: internal/caller/caller.go":  "Existing caller; tracked by #1653.",
		"app cycle: one, two":                    "Existing cycle; tracked by #1653.",
	}
	violations, counts := applyAllowlist(got, allowlist)
	assertFindings(t, violations, []string{
		"modules.json: module idle declares dependency store but does not use it; remove it",
	})
	if counts[apiImportRule] != 1 || counts[connectionRule] != 1 || counts[cycleRule] != 1 {
		t.Errorf("allowlist counts = %v, want one entry each for api imports, raw connections and cycles", counts)
	}
}

func TestUnusedDependencyOnPluginCodeDependsOnSelection(t *testing.T) {
	m := manifest{Modules: map[string]module{
		"root":    {Layer: "root", Deps: []string{"feature", "store"}},
		"feature": {Layer: "app", Paths: []string{"internal/feature/api", "plugins/feature/server"}},
		"store":   {Layer: "domain", Paths: []string{"internal/store"}},
	}}
	assertFindings(t, m.unusedDependencies(usedDependencies{}), []string{
		"modules.json: module root declares dependency store but does not use it; remove it",
	})
}
