package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

// A Key carries its immutable catalog so a plugin never has to publish
// its messages in a process-wide registry.
type Key struct {
	name    string
	catalog *Catalog
	code    string
}

func (k Key) Code() string { return k.code }

func (k Key) String() string { return k.name }

// WithCode maps a validation message to a differently named API error.
func (k Key) WithCode(code string) Key {
	k.code = code
	return k
}

type Catalog struct {
	translations map[Tag]map[string]*template.Template
}

// Key binds a declared name to a template when its package loads.
func (c *Catalog) Key(name string) Key {
	if c.translations[Default][name] == nil {
		panic("unknown message key: " + name)
	}
	return Key{name: name, catalog: c}
}

// Text renders a name in this catalog. A missing entry returns its name.
// Use Key when a misspelled constant should fail during initialization.
func (c *Catalog) Text(l Tag, name string, args Args) string {
	return Text(l, Key{name: name, catalog: c}, args)
}

// Args are the named template parameters of an entry.
type Args map[string]any

// Text renders key in language l. An unset language is Chinese.
func Text(l Tag, key Key, args Args) string {
	var t *template.Template
	if key.catalog != nil {
		t = key.catalog.translations[OrDefault(l)][key.name]
	}
	if t == nil {
		slog.Error("message key missing", "key", key.name, "lang", l)
		return key.name
	}
	var b strings.Builder
	if err := t.Execute(&b, localizedArgs(l, args)); err != nil {
		slog.Error("message render failed", "error_type", fmt.Sprintf("%T", err), "key", key.name, "lang", l)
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
	if len(out[Default]) == 0 {
		panic("empty message catalog")
	}
	return &Catalog{translations: out}
}

// load parses every catalog and requires each language to define exactly the
// keys of the others, so a missing translation fails at startup.
func load(fsys fs.FS) (map[Tag]map[string]*template.Template, error) {
	out := map[Tag]map[string]*template.Template{}
	for _, l := range Supported {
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
	zh, en := slices.Sorted(maps.Keys(out[ZH])), slices.Sorted(maps.Keys(out[EN]))
	if !slices.Equal(zh, en) {
		return nil, fmt.Errorf("message catalogs differ: zh-CN %v, en %v", zh, en)
	}
	return out, nil
}

// A small plugin can embed a single locales/<language>.json file per language.
// Its short {name} placeholders use the same names as the caller's Args.
// Larger catalogs can also use grouped Go templates and Markdown files.
var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func readDictionary(fsys fs.FS, file string, out map[string]string) error {
	data, err := fs.ReadFile(fsys, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries map[string]any
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if err := flatten(entries, "", out); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func flatten(entries map[string]any, prefix string, out map[string]string) error {
	for name, value := range entries {
		key := prefix + name
		switch v := value.(type) {
		case map[string]any:
			if err := flatten(v, key+".", out); err != nil {
				return err
			}
		case []any:
			// Keep a list addressable by the same zero-based indices as in the browser.
			items := make(map[string]any, len(v))
			for i, item := range v {
				if _, ok := item.(string); !ok {
					return fmt.Errorf("expected a message at %s.%d", key, i)
				}
				items[fmt.Sprint(i)] = item
			}
			if err := flatten(items, key+".", out); err != nil {
				return err
			}
		case string:
			if _, ok := out[key]; ok {
				return fmt.Errorf("duplicate message key %s", key)
			}
			out[key] = placeholder.ReplaceAllString(v, "{{.$1}}")
		default:
			return fmt.Errorf("expected a message or group at %s", key)
		}
	}
	return nil
}

// entries reads the raw template sources of language l.
func entries(fsys fs.FS, l Tag) (map[string]string, error) {
	dir := path.Join("locales", string(l))
	files, err := fs.Glob(fsys, path.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := readDictionary(fsys, dir+".json", out); err != nil {
		return nil, err
	}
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
			if _, ok := out[prefix+name]; ok {
				return nil, fmt.Errorf("%s: duplicate message key %s", file, prefix+name)
			}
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
			return nil, fmt.Errorf("%s: duplicate message key %s", file, key)
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, err
		}
		out[key] = string(data)
	}
	return out, nil
}

// Error is an error whose message is a catalog entry, so whoever shows it can
// render it in its reader's language. Error() renders the default Chinese message.
// Logs should render with Message(EN, err), records with their own language.
type Error struct {
	Key  Key
	Args Args
}

// NewError returns a catalog error. Error-valued args are wrapped: errors.Is
// and errors.As see through them.
func NewError(key Key, args Args) error {
	return &Error{Key: key, Args: args}
}

func (e *Error) Error() string { return e.Text(Default) }

// Text renders the error in language l.
func (e *Error) Text(l Tag) string {
	return Text(l, e.Key, e.Args)
}

func (e *Error) Unwrap() []error {
	var out []error
	for _, v := range e.Args {
		if err, ok := v.(error); ok {
			out = append(out, err)
		}
	}
	return out
}

func localizedArgs(l Tag, args Args) Args {
	if len(args) == 0 {
		return args
	}
	out := make(Args, len(args))
	for k, v := range args {
		switch x := v.(type) {
		case error:
			v = Message(l, x)
		case Localized:
			v = x.Text(l)
		}
		out[k] = v
	}
	return out
}
