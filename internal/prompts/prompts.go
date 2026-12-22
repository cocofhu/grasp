// Package prompts holds the text the server renders in a language, one
// catalog per language: everything the platform writes for Agents, and the
// few pages the server renders itself. Entries are text/template sources
// keyed "<group>.<name>", from <group>.json or <group>/<name>.md.
package prompts

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/lang"
)

// Key names one catalog entry.
type Key string

// Args are the named template parameters of an entry.
type Args map[string]any

//go:embed locales
var localeFS embed.FS

var catalogs = mustLoad(localeFS)

// Text renders key in language l. An unset language is Chinese.
func Text(l lang.Tag, key Key, args Args) string {
	t := catalogs[lang.OrDefault(l)][key]
	if t == nil {
		log.Error().Str("key", string(key)).Str("lang", string(l)).Msg("prompt key missing")
		return string(key)
	}
	var b strings.Builder
	if err := t.Execute(&b, localizedArgs(l, args)); err != nil {
		log.Error().Err(err).Str("key", string(key)).Str("lang", string(l)).Msg("prompt render failed")
		return string(key)
	}
	return b.String()
}

func mustLoad(fsys fs.FS) map[lang.Tag]map[Key]*template.Template {
	out, err := load(fsys)
	if err != nil {
		panic(err)
	}
	return out
}

// load parses every catalog and requires each language to define exactly the
// keys of the others, so a missing translation fails at startup.
func load(fsys fs.FS) (map[lang.Tag]map[Key]*template.Template, error) {
	out := map[lang.Tag]map[Key]*template.Template{}
	for _, l := range lang.Supported {
		entries, err := entries(fsys, l)
		if err != nil {
			return nil, err
		}
		catalog := make(map[Key]*template.Template, len(entries))
		for key, source := range entries {
			t, err := template.New(string(key)).Option("missingkey=error").Parse(source)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", l, key, err)
			}
			catalog[key] = t
		}
		out[l] = catalog
	}
	zh, en := slices.Sorted(maps.Keys(out[lang.ZH])), slices.Sorted(maps.Keys(out[lang.EN]))
	if !slices.Equal(zh, en) {
		return nil, fmt.Errorf("prompt catalogs differ: zh-CN %v, en %v", zh, en)
	}
	return out, nil
}

// entries reads the raw template sources of language l.
func entries(fsys fs.FS, l lang.Tag) (map[Key]string, error) {
	dir := path.Join("locales", string(l))
	files, err := fs.Glob(fsys, path.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[Key]string{}
	for _, file := range files {
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		var raw map[string]string
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		prefix := strings.TrimSuffix(path.Base(file), ".json") + "."
		for name, source := range raw {
			out[Key(prefix+name)] = source
		}
	}
	templates, err := fs.Glob(fsys, path.Join(dir, "*", "*.md"))
	if err != nil {
		return nil, err
	}
	for _, file := range templates {
		key := Key(path.Base(path.Dir(file)) + "." + strings.TrimSuffix(path.Base(file), ".md"))
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("%s: duplicate prompt key %s", file, key)
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		out[key] = string(data)
	}
	return out, nil
}
