package prompts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/template/parse"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

var update = flag.Bool("update", false, "accept the current Chinese source of every English entry")

// sourceHashesPath records which Chinese text each English entry translates.
// Embedding skips dot files, so it never ships.
const sourceHashesPath = "locales/en/.source-hashes.json"

func TestKeysMatchCatalog(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "keys.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	ast.Inspect(file, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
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
		catalog = append(catalog, string(key))
	}
	slices.Sort(catalog)
	if !slices.Equal(declared, catalog) {
		t.Fatalf("keys.go %v, catalog %v", declared, catalog)
	}
}

func TestCatalogsUseTheSameParameters(t *testing.T) {
	for key, zh := range catalogs[lang.ZH] {
		want, got := fields(zh.Tree.Root), fields(catalogs[lang.EN][key].Tree.Root)
		if !slices.Equal(want, got) {
			t.Errorf("%s: zh-CN uses %v, en uses %v", key, want, got)
		}
	}
}

func TestEnglishHasNoChinese(t *testing.T) {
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
func TestTranslationsTrackChineseSource(t *testing.T) {
	zh, err := entries(localeFS, lang.ZH)
	if err != nil {
		t.Fatal(err)
	}
	current := make(map[Key]string, len(zh))
	for key, source := range zh {
		sum := sha256.Sum256([]byte(source))
		current[key] = hex.EncodeToString(sum[:8])
	}
	if *update {
		data, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.FromSlash(sourceHashesPath), append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(filepath.FromSlash(sourceHashesPath))
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[Key]string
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
	if got := Text(lang.EN, SoloOlderOmitted, Args{"Count": 3}); !strings.HasPrefix(got, "(3 earlier messages") {
		t.Fatalf("en = %q", got)
	}
	if got := Text("", SoloRoleUser, nil); got != "用户" {
		t.Fatalf("unset language = %q", got)
	}
	if got := Text(lang.EN, ReferenceSessionEntry, Args{"ID": "r", "Title": "t", "Messages": 1}); !strings.HasSuffix(got, "(1 message") {
		t.Fatalf("singular = %q", got)
	}
	if got := Text(lang.EN, SoloMessage, Args{"Role": "User"}); got != string(SoloMessage) {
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
