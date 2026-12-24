package archguard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleAPIWidth(t *testing.T) {
	const (
		atLimit = "internal/narrow/api"
		over    = "internal/wide/api"
		nonAPI  = "internal/narrow/api/helpers"
		fixture = "example.com/apiwidth"
	)
	root := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module "+fixture+"\n\ngo 1.26\n")
	for _, pkg := range []struct {
		dir   string
		names int
	}{
		{atLimit, 40},
		{over, 41},
		{nonAPI, 41},
	} {
		var source strings.Builder
		source.WriteString(`package api

type DTO struct { ExportedField int }
type Alias = DTO
type Reader interface { Read() bool }
func (DTO) ExportedMethod() {}
const Default = 1
var Value DTO
func Open() {}
var private DTO
`)
		for index := 6; index < pkg.names; index++ {
			fmt.Fprintf(&source, "var Value%d DTO\n", index)
		}
		write(pkg.dir+"/fixture.go", source.String())
	}
	write(atLimit+"/fixture_test.go", "package api\nvar TestOnly DTO\n")
	m := manifest{
		Layers:      layers,
		Packages:    map[string]string{"internal": "sample"},
		UnitsOfWork: []string{},
		Modules: map[string]module{
			"sample": {Layer: "domain", Context: "Fixture", Summary: "API width", Dir: "internal"},
		},
	}
	findings := inspect(t, root, m, nil, "./internal/...")
	want := []string{
		"internal/wide/api: exports 41 package-level names, exceeding the 40-name budget; keep module APIs narrow [api width: example.com/apiwidth/internal/wide/api]",
	}
	assertFindings(t, findings, want)

	// A line cap for this directory must be accounted for separately.
	lineCap := map[string]string{over: "6100: previous line count"}
	got, counts := applyAllowlist(findings, lineCap)
	assertFindings(t, got, []string{
		"allowlist.json: entry \"internal/wide/api\" matches no finding; remove it",
		want[0],
	})
	if counts[apiWidthRule] != 0 {
		t.Errorf("counted %d API width entries from a line cap, want 0", counts[apiWidthRule])
	}

	got, counts = applyAllowlist(findings, map[string]string{fixture + "/" + over: "41: previous export count"})
	assertFindings(t, got, nil)
	if counts[apiWidthRule] != 1 {
		t.Errorf("counted %d API width entries, want 1", counts[apiWidthRule])
	}
}
