// Package i18nguard keeps the number of Chinese string literals in server code
// from growing while text moves to the locale catalogs.
package i18nguard

import (
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

var update = flag.Bool("update", false, "rewrite baseline.json with the current counts")

const baselinePath = "baseline.json"

func TestChineseLiteralsDoNotGrow(t *testing.T) {
	counts := countChineseLiterals(t, filepath.Join("..", ".."))
	if *update {
		data, err := json.MarshalIndent(counts, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(baselinePath, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(baselinePath)
	if err != nil {
		t.Fatal(err)
	}
	var baseline map[string]int
	if err := json.Unmarshal(data, &baseline); err != nil {
		t.Fatal(err)
	}
	for _, dir := range slices.Sorted(maps.Keys(counts)) {
		switch got, want := counts[dir], baseline[dir]; {
		case got > want:
			t.Errorf("%s: %d Chinese string literals, baseline %d. Put UI copy in web/src/locales and Agent text in internal/prompts", dir, got, want)
		case got < want:
			t.Errorf("%s: %d Chinese string literals, baseline %d. Run go test ./internal/i18nguard -update to keep the reduction", dir, got, want)
		}
	}
	for dir, want := range baseline {
		if _, ok := counts[dir]; !ok && want > 0 {
			t.Errorf("%s: no Chinese string literals left, baseline %d. Run go test ./internal/i18nguard -update", dir, want)
		}
	}
}

// countChineseLiterals counts, per directory under root, the string literals
// of non-test Go files that contain Chinese.
func countChineseLiterals(t *testing.T, root string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		n := 0
		ast.Inspect(file, func(node ast.Node) bool {
			if lit, ok := node.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.ContainsFunc(lit.Value, isHan) {
				n++
			}
			return true
		})
		if n > 0 {
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			counts[filepath.ToSlash(rel)] += n
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return counts
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }
