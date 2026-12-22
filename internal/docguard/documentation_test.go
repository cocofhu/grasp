// Package docguard checks the architecture documentation against the manifest.
package docguard

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	markdownhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

// manifestPath names the module manifests in messages.
const manifestPath = "modules"

var updateModuleDocs = flag.Bool("update-module-docs", false, "refresh manifest blocks in MODULE.md files")

var moduleHeadings = []string{
	"Context", "Responsibilities", "Owned tables", "Public API",
	"Allowed dependencies", "Invariants", "In-process state", "Tests",
}

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	// Keep literal HTML links visible to the tokenizer. The rendered bytes are
	// read locally by the test and are never served.
	goldmark.WithRendererOptions(markdownhtml.WithUnsafe()),
)

type moduleEntry struct {
	Paths  []string `json:"paths"`
	Tables []string `json:"tables"`
	Deps   []string `json:"deps"`
}

type documentationManifest struct {
	Modules map[string]moduleEntry `json:"modules"`
	Seams   map[string]struct {
		Definition string `json:"definition"`
	} `json:"seams"`
}

func TestModuleDocumentation(t *testing.T) {
	root := filepath.Join("..", "..")
	repo := os.DirFS(root)
	files, err := documentationFiles(repo)
	if err != nil {
		t.Fatal(err)
	}

	pending := map[string][]byte{}
	for _, filename := range slices.Sorted(maps.Keys(files)) {
		source, err := fs.ReadFile(repo, filename)
		if err != nil {
			t.Error(err)
			continue
		}

		module := files[filename]
		next, err := checkDocument(repo, filename, source, module)
		if err != nil {
			t.Errorf("%s: %v", filename, err)
			continue
		}
		if !bytes.Equal(source, next) {
			pending[filename] = next
		}
	}
	if t.Failed() {
		return
	}
	for _, filename := range slices.Sorted(maps.Keys(pending)) {
		if !*updateModuleDocs {
			t.Errorf("%s: generated sections differ from %s. Run go test ./internal/docguard -run '^TestModuleDocumentation$' -args -update-module-docs", filename, manifestPath)
			continue
		}
		if err := os.WriteFile(filepath.Join(root, filename), pending[filename], 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func documentationFiles(repo fs.FS) (map[string]*moduleEntry, error) {
	data, err := buildmanifest.ModulesJSON(repo, ".")
	if err != nil {
		return nil, err
	}
	var manifest documentationManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", manifestPath, err)
	}
	if len(manifest.Modules) == 0 || manifest.Seams == nil {
		return nil, fmt.Errorf("%s must declare modules and seams", manifestPath)
	}

	files := map[string]*moduleEntry{}
	for name, module := range manifest.Modules {
		if path.Base(name) != name || name == "." || name == ".." || name == "" {
			return nil, fmt.Errorf("%s: invalid module name %q", manifestPath, name)
		}
		dir := path.Join("internal", name)
		if plugin := path.Join("plugins", name); slices.Contains(module.Paths, plugin) {
			dir = plugin
		}
		if _, err := fs.Stat(repo, path.Join(dir, "MODULE.md")); errors.Is(err, fs.ErrNotExist) && !slices.Contains(module.Paths, dir) {
			for _, source := range module.Paths {
				if !strings.HasPrefix(source, "plugins/") {
					continue
				}
				for d := source; d != "plugins" && d != "."; d = path.Dir(d) {
					if _, err := fs.Stat(repo, path.Join(d, "MODULE.md")); err == nil {
						dir = d
						break
					}
				}
				if strings.HasPrefix(dir, "plugins/") {
					break
				}
			}
		}
		filename := path.Join(dir, "MODULE.md")
		if files[filename] != nil {
			return nil, fmt.Errorf("duplicate module documentation: %s", filename)
		}
		files[filename] = &module
	}
	for name, seam := range manifest.Seams {
		if !fs.ValidPath(seam.Definition) || seam.Definition == "." {
			return nil, fmt.Errorf("%s: invalid definition path %q for seam %s", manifestPath, seam.Definition, name)
		}
		files[path.Join(seam.Definition, "SEAM.md")] = nil
	}

	// Also validate source documentation outside the manifest, including the
	// gateway driver seam. Fixtures that belong to guard tests are skipped.
	for _, dir := range []string{"internal", "plugins", "sandbox-gateway"} {
		err := addUnlistedDocuments(repo, dir, files)
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func addUnlistedDocuments(repo fs.FS, dir string, files map[string]*moduleEntry) error {
	return fs.WalkDir(repo, dir, func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "node_modules", "testdata", "vendor", "locales":
				return fs.SkipDir
			}
			if strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Name() == "MODULE.md" || entry.Name() == "SEAM.md" {
			if _, registered := files[filename]; !registered {
				files[filename] = nil
			}
		}
		return nil
	})
}

func checkDocument(repo fs.FS, filename string, source []byte, module *moduleEntry) ([]byte, error) {
	if offset := bytes.IndexFunc(source, func(r rune) bool { return unicode.Is(unicode.Han, r) }); offset != -1 {
		line := bytes.Count(source[:offset], []byte("\n")) + 1
		return nil, fmt.Errorf("line %d: use English in module and seam documentation", line)
	}
	doc := markdown.Parser().Parse(text.NewReader(source))
	if err := checkLinks(repo, filename, source, doc); err != nil {
		return nil, err
	}
	if path.Base(filename) != "MODULE.md" {
		return source, nil
	}

	headings := map[string][]int{}
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		heading, ok := node.(*ast.Heading)
		if !ok || heading.Level != 2 || heading.Lines().Len() != 1 {
			continue
		}
		line := heading.Lines().At(0)
		name := strings.TrimSpace(string(line.Value(source)))
		headings[name] = append(headings[name], bytes.Count(source[:line.Start], []byte("\n")))
	}
	for _, name := range moduleHeadings {
		if n := len(headings[name]); n != 1 {
			return nil, fmt.Errorf("expected one %q heading, found %d", "## "+name, n)
		}
	}
	if module == nil {
		return source, nil
	}

	lines := strings.Split(string(source), "\n")
	type generatedSection struct {
		name   string
		values []string
	}
	sections := []generatedSection{
		{name: "Owned tables", values: module.Tables},
		{name: "Allowed dependencies", values: module.Deps},
	}
	// Process from the bottom so edits never change any unprocessed line index.
	slices.SortFunc(sections, func(left, right generatedSection) int {
		return headings[right.name][0] - headings[left.name][0]
	})
	for _, section := range sections {
		var err error
		lines, err = renderSection(lines, headings[section.name][0], section.name, section.values)
		if err != nil {
			return nil, err
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}

func renderSection(lines []string, heading int, title string, entries []string) ([]string, error) {
	label := strings.ToLower(title)
	begin := "<!-- BEGIN GENERATED: " + label + " -->"
	end := "<!-- END GENERATED: " + label + " -->"
	start, finish := slices.Index(lines, begin), slices.Index(lines, end)
	if start <= heading || finish <= start ||
		slices.Contains(lines[start+1:], begin) || slices.Contains(lines[finish+1:], end) {
		return nil, fmt.Errorf("expected one complete generated block after %q", "## "+title)
	}
	// The first nonblank line of the section starts its generated block.
	for _, line := range lines[heading+1 : start] {
		if strings.TrimSpace(line) != "" {
			return nil, fmt.Errorf("place the generated block directly after %q", "## "+title)
		}
	}

	for _, line := range lines[start+1 : finish] {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			return nil, fmt.Errorf("close the generated block for %q before the next heading", title)
		}
	}

	content := make([]string, 0, max(1, len(entries)))
	for _, entry := range slices.Sorted(slices.Values(entries)) {
		content = append(content, "- `"+entry+"`")
	}
	if len(content) == 0 {
		content = append(content, "None.")
	}
	return slices.Replace(lines, start+1, finish, content...), nil
}

func checkLinks(repo fs.FS, filename string, source []byte, doc ast.Node) error {
	var rendered bytes.Buffer
	if err := markdown.Renderer().Render(&rendered, source, doc); err != nil {
		return err
	}
	tokens := html.NewTokenizer(&rendered)
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if err := tokens.Err(); err != io.EOF {
				return err
			}
			return nil
		case html.StartTagToken, html.SelfClosingTagToken:
			for _, attribute := range tokens.Token().Attr {
				if attribute.Key == "href" || attribute.Key == "src" {
					if err := checkLink(repo, filename, attribute.Val); err != nil {
						return err
					}
				}
			}
		}
	}
}

func checkLink(repo fs.FS, filename, destination string) error {
	target, err := url.Parse(strings.TrimSpace(destination))
	if err != nil {
		return fmt.Errorf("invalid link %q: %w", destination, err)
	}
	if target.IsAbs() || target.Host != "" || target.Path == "" {
		return nil
	}

	resolved := path.Join(path.Dir(filename), target.Path)
	if strings.HasPrefix(target.Path, "/") {
		resolved = path.Clean(strings.TrimPrefix(target.Path, "/"))
	}
	// Package-directory links are navigable in GitHub as well as file links.
	if _, err := fs.Stat(repo, resolved); err != nil {
		return fmt.Errorf("link %q resolves to %q: %w", destination, resolved, err)
	}
	return nil
}
