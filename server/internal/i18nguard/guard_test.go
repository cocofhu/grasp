// Package i18nguard keeps Chinese text out of server code: UI copy belongs in
// web/src/locales and text the server renders in internal/prompts.
package i18nguard

import (
	"encoding/json"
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

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// allowlist.json maps a file, or a file and one of its top-level declarations
// ("path#Name", "path#Type.Method"), to why it may hold Chinese literals.
const allowlistPath = "allowlist.json"

func TestNoChineseLiterals(t *testing.T) {
	data, err := os.ReadFile(allowlistPath)
	if err != nil {
		t.Fatal(err)
	}
	var allowed map[string]string
	if err := json.Unmarshal(data, &allowed); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	repository := filepath.Join(root, "..")
	dirs, err := buildmanifest.ServerPluginDirs(repository)
	if err != nil {
		t.Fatal(err)
	}
	literals := chineseLiterals(t, root)
	for _, dir := range dirs {
		for _, lit := range chineseLiterals(t, filepath.Join(repository, dir)) {
			lit.file = filepath.ToSlash(filepath.Join(dir, lit.file))
			lit.decl = filepath.ToSlash(filepath.Join(dir, lit.decl))
			literals = append(literals, lit)
		}
	}
	used := map[string]bool{}
	for _, lit := range literals {
		switch {
		case allowed[lit.decl] != "":
			used[lit.decl] = true
		case allowed[lit.file] != "":
			used[lit.file] = true
		default:
			t.Errorf("%s: Chinese literal in %s. Put UI copy in web/src/locales and server text in internal/prompts", lit.pos, lit.decl)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(allowed)) {
		if strings.TrimSpace(allowed[key]) == "" {
			t.Errorf("%s: allowlist entry has no reason", key)
		}
		if !used[key] {
			t.Errorf("%s: allowlist entry matches no Chinese literal; remove it", key)
		}
	}
}

type literal struct {
	pos        token.Position
	file, decl string
}

// chineseLiterals finds the string literals of non-test Go files under root
// that contain Chinese, with the file and top-level declaration holding each.
func chineseLiterals(t *testing.T, root string) []literal {
	t.Helper()
	var out []literal
	fset := token.NewFileSet()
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
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			for _, d := range declarations(decl) {
				ast.Inspect(d.node, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.ContainsFunc(lit.Value, isHan) {
						out = append(out, literal{pos: fset.Position(lit.Pos()), file: rel, decl: rel + "#" + d.name})
					}
					return true
				})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type namedNode struct {
	name string
	node ast.Node
}

// declarations splits a top-level declaration into its named parts: a
// function or method, or each spec of a const, var or type block.
func declarations(decl ast.Decl) []namedNode {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		name := d.Name.Name
		if d.Recv != nil && len(d.Recv.List) > 0 {
			name = receiverType(d.Recv.List[0].Type) + "." + name
		}
		return []namedNode{{name, d}}
	case *ast.GenDecl:
		var out []namedNode
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.ValueSpec:
				out = append(out, namedNode{s.Names[0].Name, s})
			case *ast.TypeSpec:
				out = append(out, namedNode{s.Name.Name, s})
			}
		}
		return out
	}
	return nil
}

func receiverType(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverType(e.X)
	case *ast.IndexExpr:
		return receiverType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }
