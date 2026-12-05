package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// guardAllowed are the Chinese literals shipped code may keep outside the
// catalog, by file and literal, each with its reason.
var guardAllowed = map[string]string{
	"internal/provider/codex/auth.go#请重新粘贴登录文件":          "Recognizes the refused-login phrase older servers wrote into records.",
	"internal/provider/kimicode/explain.go#开放平台 api key": "Recognizes Kimi's own Chinese error text for a platform key.",
	"internal/provider/kimicode/explain.go#未设置":          "Recognizes Kimi's own Chinese error text for a missing key.",
	"internal/provider/kimicode/explain.go#模型不存在":        "Recognizes Kimi's own Chinese error text for a missing model.",
	"internal/provider/kimicode/explain.go#模型不可用":        "Recognizes Kimi's own Chinese error text for an unavailable model.",
	"internal/provider/kimicode/explain.go#无权使用":         "Recognizes Kimi's own Chinese error text for a forbidden model.",
}

// TestNoChineseOutsideTheCatalog keeps the runtime's words in the catalog, so
// every one of them has an English twin.
func TestNoChineseOutsideTheCatalog(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "web" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || rel == "internal/i18n/catalog.go" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				return true
			}
			key := rel + "#" + s
			if _, ok := guardAllowed[key]; !ok {
				t.Errorf("%s: Chinese literal %q: move it to the catalog", rel, s)
			}
			seen[key] = true
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, reason := range guardAllowed {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s: allowlisted without a reason", key)
		}
		if !seen[key] {
			t.Errorf("%s: allowlisted but no longer present", key)
		}
	}
}
