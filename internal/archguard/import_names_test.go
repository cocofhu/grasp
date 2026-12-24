package archguard

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// Go scopes imports to a file. Keep local names unambiguous across all files
// of a package, including its in-package tests. External tests have their own scope.
func TestPackageImportNames(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	_, _, plugins, _, err := architectureSources(root)
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := packages.Load(&packages.Config{
		Dir: root, Tests: true,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedDeps,
	}, append([]string{"./internal/...", "./cmd/...", "./kernel/..."}, plugins...)...)
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) != 0 {
		t.Fatal("cannot load packages for import checks")
	}
	// The test variant includes the production files as well.
	scopes := make(map[string]*packages.Package)
	for _, pkg := range pkgs {
		prev := scopes[pkg.PkgPath]
		if prev == nil || len(pkg.GoFiles) > len(prev.GoFiles) {
			scopes[pkg.PkgPath] = pkg
		}
	}
	for path, pkg := range scopes {
		if !strings.HasSuffix(path, ".test") {
			checkImportNames(t, pkg)
		}
	}
}

type importBinding struct {
	value string
	pos   token.Position
}

func checkImportNames(t *testing.T, pkg *packages.Package) {
	byName, byPath := make(map[string]importBinding), make(map[string]importBinding)
	check := func(seen map[string]importBinding, key, value string, pos token.Position) {
		if prev, ok := seen[key]; !ok {
			seen[key] = importBinding{value, pos}
		} else if prev.value != value {
			t.Errorf("%s: %q paired with %q, but %s pairs it with %q", pos, key, value, prev.pos, prev.value)
		}
	}
	fset := token.NewFileSet()
	for _, filename := range pkg.GoFiles {
		file, err := parser.ParseFile(fset, filename, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(path, coreImportPrefix) {
				continue
			}
			pos := fset.Position(spec.Pos())
			dep := pkg.Imports[path]
			if dep == nil || dep.Name == "" {
				t.Fatalf("%s: missing package name for %q", pos, path)
			}
			name := dep.Name
			if spec.Name != nil {
				name = spec.Name.Name
			}
			if name != "_" && name != "." {
				check(byName, name, path, pos)
				check(byPath, path, name, pos)
			}
		}
	}
}
