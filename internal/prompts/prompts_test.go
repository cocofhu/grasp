package prompts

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

	"github.com/cocofhu/grasp/internal/lang"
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
	entries, err := entries(files, lang.EN)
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
	if _, err := load(files); err == nil || !strings.Contains(err.Error(), "duplicate prompt key contract.example") {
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
	seen := map[string]string{}
	for _, dir := range dirs {
		t.Run(filepath.Base(filepath.Dir(dir)), func(t *testing.T) {
			localeFS := os.DirFS(dir)
			catalogs, err := load(localeFS)
			if err != nil {
				t.Fatal(err)
			}
			for key := range catalogs[lang.ZH] {
				if other := seen[key]; other != "" {
					t.Errorf("duplicate key %s in %s and %s", key, other, dir)
				}
				seen[key] = dir
			}
			checkKeys(t, dir, catalogs)
			checkParameters(t, catalogs)
			checkEnglish(t, localeFS)
			checkSourceHashes(t, dir, localeFS)
			checkWebCopy(t, localeFS)
		})
	}
}

func checkKeys(t *testing.T, dir string, catalogs map[lang.Tag]map[string]*template.Template) {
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
	for key := range catalogs[lang.ZH] {
		catalog = append(catalog, key)
	}
	slices.Sort(catalog)
	if !slices.Equal(declared, catalog) {
		t.Fatalf("keys.go %v, catalog %v", declared, catalog)
	}
}

func checkParameters(t *testing.T, catalogs map[lang.Tag]map[string]*template.Template) {
	for key, zh := range catalogs[lang.ZH] {
		want, got := fields(zh.Tree.Root), fields(catalogs[lang.EN][key].Tree.Root)
		if !slices.Equal(want, got) {
			t.Errorf("%s: zh-CN uses %v, en uses %v", key, want, got)
		}
	}
}

func checkEnglish(t *testing.T, localeFS fs.FS) {
	sources, err := entries(localeFS, lang.EN)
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
	zh, err := entries(localeFS, lang.ZH)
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
			t.Errorf("%s: no English translation recorded; write en, then run go test ./internal/prompts -update", key)
		default:
			t.Errorf("%s: Chinese text changed since its English translation; update en, then run go test ./internal/prompts -update", key)
		}
	}
	for key := range recorded {
		if _, ok := current[key]; !ok {
			t.Errorf("%s: stale entry; run go test ./internal/prompts -update", key)
		}
	}
}

func TestTextRendersNamedArguments(t *testing.T) {
	src := MustLoad(os.DirFS("../../plugins/agent-loop/messages"))
	olderOmitted := src.Key("conversation.older_omitted")
	roleUser := src.Key("conversation.role_user")
	conversationMessage := src.Key("conversation.message")

	if got := Text(lang.EN, olderOmitted, Args{"Count": 3}); !strings.HasPrefix(got, "(3 earlier messages") {
		t.Fatalf("en = %q", got)
	}
	if got := Text("", roleUser, nil); got != "用户" {
		t.Fatalf("unset language = %q", got)
	}
	if got := Text(lang.EN, conversationMessage, Args{"Role": "User"}); got != conversationMessage.String() {
		t.Fatalf("missing argument rendered %q", got)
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
