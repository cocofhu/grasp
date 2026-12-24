package i18n

import (
	"crypto/sha256"
	"encoding/hex"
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
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"text/template"
	"text/template/parse"
	"unicode"
)

var update = flag.Bool("update", false, "accept the current Chinese source of every English entry")

// sourceHashesPath records which Chinese text each English entry translates.
// Embedding skips dot files, so it never ships.
const sourceHashesPath = "locales/en/.source-hashes.json"

func TestMarkdownCatalogEntries(t *testing.T) {
	const source = "\n\n## {{.Heading}}\n"
	files := fstest.MapFS{
		"locales/en/contract/example.md": {Data: []byte(source)},
	}
	entries, err := entries(files, EN)
	if err != nil || entries["contract.example"] != source {
		t.Fatalf("Markdown source = %q, %v", entries["contract.example"], err)
	}
	if _, err := load(files); err == nil {
		t.Fatal("accepted a missing Chinese template")
	}
	files["locales/zh-CN/contract/example.md"] = &fstest.MapFile{Data: []byte(source)}
	if _, err := load(files); err != nil {
		t.Fatal(err)
	}
	files["locales/en/contract.json"] = &fstest.MapFile{Data: []byte(`{"example":"duplicate"}`)}
	if _, err := load(files); err == nil || !strings.Contains(err.Error(), "duplicate message key contract.example") {
		t.Fatalf("duplicate Markdown and JSON key: %v", err)
	}
}

// TestPluginCatalogs validates installed sources directly, including plugins
// that the current build profile does not link.
func TestPluginCatalogs(t *testing.T) {
	dirs, err := filepath.Glob("../../plugins/*/messages")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("discover plugin catalogs: %v", err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(filepath.Dir(dir)), func(t *testing.T) {
			localeFS := os.DirFS(dir)
			catalogs, err := load(localeFS)
			if err != nil {
				t.Fatal(err)
			}
			// Names are local to each plugin. Public API identifiers are checked by gen-errcodes.
			checkKeys(t, dir, catalogs)
			checkParameters(t, catalogs)
			checkEnglish(t, localeFS)
			checkSourceHashes(t, dir, localeFS)
		})
	}
}

func checkKeys(t *testing.T, dir string, catalogs map[Tag]map[string]*template.Template) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "keys.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 1 {
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Key" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				t.Fatalf("prompt keys must be string literals")
			}

			key, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			declared = append(declared, key)
		}
		return true
	})
	slices.Sort(declared)
	var catalog []string
	for key := range catalogs[ZH] {
		catalog = append(catalog, key)
	}
	slices.Sort(catalog)
	if !slices.Equal(declared, catalog) {
		t.Fatalf("keys.go %v, catalog %v", declared, catalog)
	}
}

func checkParameters(t *testing.T, catalogs map[Tag]map[string]*template.Template) {
	for key, zh := range catalogs[ZH] {
		want, got := fields(zh.Tree.Root), fields(catalogs[EN][key].Tree.Root)
		if !slices.Equal(want, got) {
			t.Errorf("%s: zh-CN uses %v, en uses %v", key, want, got)
		}
	}
}

func checkEnglish(t *testing.T, localeFS fs.FS) {
	sources, err := entries(localeFS, EN)
	if err != nil {
		t.Fatal(err)
	}
	for key, source := range sources {
		if strings.ContainsFunc(source, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("%s: %q", key, source)
		}
	}
}

// A Chinese edit must be followed by the English one; -update then records
// the Chinese text the English now translates.
func checkSourceHashes(t *testing.T, dir string, localeFS fs.FS) {
	zh, err := entries(localeFS, ZH)
	if err != nil {
		t.Fatal(err)
	}
	current := make(map[string]string, len(zh))
	for key, source := range zh {
		sum := sha256.Sum256([]byte(source))
		current[key] = hex.EncodeToString(sum[:8])
	}
	if *update {
		data, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sourceHashesPath), append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, sourceHashesPath))
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]string
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, key := range slices.Sorted(maps.Keys(current)) {
		switch recorded[key] {
		case current[key]:
		case "":
			t.Errorf("%s: no English translation recorded; write en, then run go test ./kernel/i18n -update", key)
		default:
			t.Errorf("%s: Chinese text changed since its English translation; update en, then run go test ./kernel/i18n -update", key)
		}
	}
	for key := range recorded {
		if _, ok := current[key]; !ok {
			t.Errorf("%s: stale entry; run go test ./kernel/i18n -update", key)
		}
	}
}

// fields lists the parameter names a template reads, sorted and unique.
func fields(node parse.Node) []string {
	var out []string
	var walk func(parse.Node)
	walk = func(n parse.Node) {
		switch n := n.(type) {
		case *parse.ListNode:
			if n != nil {
				for _, c := range n.Nodes {
					walk(c)
				}
			}
		case *parse.ActionNode:
			walk(n.Pipe)
		case *parse.IfNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.RangeNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.WithNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.PipeNode:
			if n != nil {
				for _, c := range n.Cmds {
					walk(c)
				}
			}
		case *parse.CommandNode:
			for _, a := range n.Args {
				walk(a)
			}
		case *parse.FieldNode:
			out = append(out, strings.Join(n.Ident, "."))
		}
	}
	walk(node)
	slices.Sort(out)
	return slices.Compact(out)
}

func TestCatalogIsolation(t *testing.T) {
	catalog := func(english string) *Catalog {
		return MustLoad(fstest.MapFS{
			"locales/zh-CN/item.json": {Data: []byte("{\"limit\":\"上限 {{.Count}}\"}")},
			"locales/en/item.json":    {Data: []byte(english)},
		})
	}
	a := catalog("{\"limit\":\"at most {{.Count}}\"}")
	b := catalog("{\"limit\":\"only {{.Count}}\"}")
	args := Args{"Count": 3}
	if a.Text(EN, "item.limit", args) != "at most 3" || b.Text(EN, "item.limit", args) != "only 3" {
		t.Fatal("catalogs must not share entries")
	}
	if got := a.Text("", "item.limit", args); got != "上限 3" {
		t.Fatalf("default = %q", got)
	}
	if got := b.Text(EN, "item.limit", nil); got != "item.limit" {
		t.Fatalf("bad argument fallback = %q", got)
	}
	if got := b.Text(EN, "item.unknown", nil); got != "item.unknown" {
		t.Fatalf("unknown key fallback = %q", got)
	}
}

func TestInvalidCatalog(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"empty", "{}"}, {"malformed", "{"}, {"invalidTemplate", `{"key":"{{"}`}, {"undeclaredKey", `{"key":"value"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("accepted invalid catalog or key")
				}
			}()
			files := fstest.MapFS{"locales/en/data.json": {Data: []byte(tc.source)}, "locales/zh-CN/data.json": {Data: []byte(tc.source)}}
			catalog := MustLoad(files)
			if tc.name == "undeclaredKey" {
				catalog.Key("data.unknown")
			}
		})
	}
}

func TestSingleFileCatalog(t *testing.T) {
	files := fstest.MapFS{
		"locales/en.json":    {Data: []byte(`{"TooLarge":"Limit: {limit} MB","nested":{"value":"Value {id}"}}`)},
		"locales/zh-CN.json": {Data: []byte(`{"TooLarge":"不能超过 {limit} MB","nested":{"value":"值 {id}"}}`)},
	}
	c := MustLoad(files)
	if got := c.Text("zh-CN", "TooLarge", Args{"limit": 100}); got != "不能超过 100 MB" {
		t.Fatal(got)
	}
	if got := c.Text(EN, "nested.value", Args{"id": "{user input}"}); got != "Value {user input}" {
		t.Fatal(got)
	}
	for _, bad := range []string{"[", `{"nested":{"value":false}}`, `{"nested.value":"duplicate","nested":{"value":"value"}}`} {
		files["locales/en.json"].Data = []byte(bad)
		if _, err := entries(files, EN); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	files["locales/en.json"].Data = []byte(`{"nested":{"value":"flat"}}`)
	files["locales/en/nested.json"] = &fstest.MapFile{Data: []byte(`{"value":"grouped"}`)}
	if _, err := entries(files, EN); err == nil {
		t.Fatal("accepted duplicate across layouts")
	}
}

func TestCatalogMessageLists(t *testing.T) {
	files := fstest.MapFS{
		"locales/zh-CN.json": {Data: []byte(`{"example":["first", "second"]}`)},
		"locales/en.json":    {Data: []byte(`{"example":["one", "two"]}`)},
	}
	if got := MustLoad(files).Text(EN, "example.1", nil); got != "two" {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"example":["one"]}`, `{"example":["one", false]}`, `{"example":["one", "two"], "example.0":"duplicate"}`} {
		files["locales/en.json"].Data = []byte(bad)
		if _, err := load(files); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
