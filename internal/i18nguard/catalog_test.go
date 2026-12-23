package i18nguard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/kernel/i18n"
)

// Web and stored errors have different template formats but must agree on
// wording, parameter names and plugin ownership.
func TestPluginErrorCopy(t *testing.T) {
	files, err := filepath.Glob("../../plugins/*/messages/locales/*/errors.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("error catalogs: %v", err)
	}
	for _, file := range files {
		t.Run(file, func(t *testing.T) { checkPluginErrorCopy(t, file) })
	}
}
func checkPluginErrorCopy(t *testing.T, file string) {
	lang := filepath.Base(filepath.Dir(file))
	dir := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var catalog map[string]string
	var web struct{ Errors map[string]string }
	var definitions map[string]struct{ Code string }
	if err := json.Unmarshal(read(file), &catalog); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(read(filepath.Join(dir, "locales", lang+".json")), &web); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(read(filepath.Join(dir, "errors.yaml")), &definitions); err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for name, d := range definitions {
		if d.Code == "" {
			d.Code = name
		}
		codes[d.Code] = true
	}
	placeholder := regexp.MustCompile("\\{\\{\\.(\\w)(\\w*)\\}\\}")
	for code, src := range catalog {
		if !codes[code] {
			t.Errorf("%s is not declared by %s", code, dir)
		}
		want := placeholder.ReplaceAllStringFunc(src, func(m string) string {
			p := placeholder.FindStringSubmatch(m)
			return "{" + strings.ToLower(p[1]) + p[2] + "}"
		})
		if got := web.Errors[code]; got != want {
			t.Errorf("web copy of %s is %q, catalog renders %q", code, got, want)
		}
	}
}

// Every declared pair should be consumable by the kernel without linking its
// owner, including plugins that are absent from the current product profile.
func TestPortableLocaleFiles(t *testing.T) {
	dirs, err := filepath.Glob("../../plugins/*/locales")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("discover locales: %v", err)
	}
	for _, dir := range append(dirs, "../../kernel/errors/locales") {
		owner := filepath.Dir(dir)
		t.Run(filepath.Base(owner), func(t *testing.T) {
			catalog := i18n.MustLoad(os.DirFS(owner))
			if filepath.Base(owner) == "errors" {
				for _, language := range i18n.Supported {
					if got := catalog.Text(language, "errors.resource_not_found", nil); got == "" || got == "errors.resource_not_found" {
						t.Errorf("missing fallback for %s", language)
					}
				}
			}
		})
	}
}
