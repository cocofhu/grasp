// Package prompts renders bilingual templates from plugin-owned catalogs.
package prompts

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
)

// A Key carries its immutable catalog so a plugin never has to publish
// its messages in a process-wide registry.
type Key struct {
	name    string
	catalog *Catalog
	code    apperr.Code
}

func (k Key) String() string { return k.name }

// WithCode maps a validation message to a differently named API error.
func (k Key) WithCode(code apperr.Code) Key {
	k.code = code
	return k
}

type Catalog struct {
	translations map[lang.Tag]map[string]*template.Template
}

// Key binds a declared name to a template when its package loads.
func (c *Catalog) Key(name string) Key {
	if c.translations[lang.Default][name] == nil {
		panic("unknown prompt key: " + name)
	}
	return Key{name: name, catalog: c}
}

// Args are the named template parameters of an entry.
type Args map[string]any

// Text renders key in language l. An unset language is Chinese.
func Text(l lang.Tag, key Key, args Args) string {
	var t *template.Template
	if key.catalog != nil {
		t = key.catalog.translations[lang.OrDefault(l)][key.name]
	}
	if t == nil {
		log.Error().Str("key", key.name).Str("lang", string(l)).Msg("prompt key missing")
		return key.name
	}
	var b strings.Builder
	if err := t.Execute(&b, localizedArgs(l, args)); err != nil {
		log.Error().Err(err).Str("key", key.name).Str("lang", string(l)).Msg("prompt render failed")
		return key.name
	}
	return b.String()
}

// MustLoad checks both translations before a plugin can render a message.
func MustLoad(fsys fs.FS) *Catalog {
	out, err := load(fsys)
	if err != nil {
		panic(err)
	}
	return &Catalog{translations: out}
}

// load parses every catalog and requires each language to define exactly the
// keys of the others, so a missing translation fails at startup.
func load(fsys fs.FS) (map[lang.Tag]map[string]*template.Template, error) {
	out := map[lang.Tag]map[string]*template.Template{}
	for _, l := range lang.Supported {
		entries, err := entries(fsys, l)
		if err != nil {
			return nil, err
		}
		catalog := make(map[string]*template.Template, len(entries))
		for key, source := range entries {
			t, err := template.New(key).Option("missingkey=error").Parse(source)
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
func entries(fsys fs.FS, l lang.Tag) (map[string]string, error) {
	dir := path.Join("locales", string(l))
	files, err := fs.Glob(fsys, path.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, file := range files {
		if strings.HasPrefix(path.Base(file), ".") {
			continue
		}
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
			out[prefix+name] = source
		}
	}
	templates, err := fs.Glob(fsys, path.Join(dir, "*", "*.md"))
	if err != nil {
		return nil, err
	}
	for _, file := range templates {
		key := path.Base(path.Dir(file)) + "." + strings.TrimSuffix(path.Base(file), ".md")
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
