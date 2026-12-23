// Command gen-errcodes builds error constants for their owners and manifests for the browser.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

func main() {
	out := flag.String("out", "web/src/data/errorCodes.generated.json", "code manifest (the ID manifest is written beside it)")
	check := flag.Bool("check", false, "verify generated error catalogs")
	flag.Parse()
	if err := generate(".", *out, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var (
	wireCode   = regexp.MustCompile("^[a-z][a-z0-9_]*$")
	exported   = regexp.MustCompile("^[A-Z][a-zA-Z0-9]*$")
	pluginName = regexp.MustCompile("^[a-z][a-z0-9]*(-[a-z0-9]+)*$")
)

type entry struct {
	Code string `yaml:"code"`
	Kind string `yaml:"kind"`
	ID   string `yaml:"id"`
}

type catalog struct {
	dir, owner, pkg, rootPkg string
	entries                  map[string]entry
}

const kernelName = "kernel"
const kernelDir = kernelName + "/errors"

func readCatalog(repo fs.FS, file string) (catalog, error) {
	c := catalog{dir: path.Dir(file), owner: "Kernel", pkg: "apperr"}
	raw, err := fs.ReadFile(repo, file)
	if err != nil {
		return catalog{}, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&c.entries); err != nil {
		return catalog{}, err
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		if err != nil {
			return catalog{}, fmt.Errorf("trailing document in %s: %w", file, err)
		}
		return catalog{}, fmt.Errorf("%s must contain exactly one YAML document", file)
	}
	if len(c.entries) == 0 {
		return catalog{}, fmt.Errorf("no errors declared")
	}
	if c.dir != kernelDir {
		name := path.Base(c.dir)
		if !pluginName.MatchString(name) || name == kernelName {
			return catalog{}, fmt.Errorf("invalid plugin name %q", name)
		}
		c.owner = ""
		for part := range strings.SplitSeq(name, "-") {
			c.owner += strings.ToUpper(part[:1]) + part[1:]
		}
		c.pkg = strings.ReplaceAll(name, "-", "") + "codes"
		entrypoint := path.Join(c.dir, "plugin.go")
		source, err := fs.ReadFile(repo, entrypoint)
		if err != nil {
			return catalog{}, err
		}
		f, err := parser.ParseFile(token.NewFileSet(), entrypoint, source, parser.PackageClauseOnly)
		if err != nil {
			return catalog{}, err
		}
		c.rootPkg = f.Name.Name
	}
	for _, name := range slices.Sorted(maps.Keys(c.entries)) {
		e := c.entries[name]
		if !exported.MatchString(name) || (e.Code != "" && !wireCode.MatchString(e.Code)) || !exported.MatchString(e.Kind) {
			return catalog{}, fmt.Errorf("invalid declaration %q = %+v", name, e)
		}
		if e.ID == "" {
			e.ID = name
		} else if c.dir != kernelDir || !exported.MatchString(e.ID) {
			return catalog{}, fmt.Errorf("invalid ID override for %s", name)
		}
		e.ID = c.owner + "." + e.ID
		// Existing endpoints may keep a stable legacy code. New declarations
		// use the qualified identifier both in Go and on the wire.
		if e.Code == "" {
			e.Code = e.ID
		}
		c.entries[name] = e
	}
	return c, nil
}

func declarations(repo fs.FS) ([]catalog, error) {
	paths, err := fs.Glob(repo, "plugins/*/errors.yaml")
	if err != nil {
		return nil, err
	}
	var catalogs []catalog
	sources := make(map[string]string)
	for _, file := range append([]string{kernelDir + "/errors.yaml"}, paths...) {
		c, err := readCatalog(repo, file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, name := range slices.Sorted(maps.Keys(c.entries)) {
			e := c.entries[name]
			for _, value := range slices.Compact([]string{e.ID, e.Code}) {
				if prev, found := sources[value]; found {
					return nil, fmt.Errorf("%s: duplicate error %s in %s", file, value, prev)
				}
				sources[value] = file
			}
		}
		catalogs = append(catalogs, c)
	}
	// Every category has a concrete kernel fallback. The kernel owns this
	// vocabulary and adding a plugin cannot introduce a new category.
	kinds := catalogs[0].kinds()
	for _, c := range catalogs {
		for _, e := range c.entries {
			if !slices.Contains(kinds, e.Kind) {
				return nil, fmt.Errorf("%s: unknown kind %s for %s (missing Kernel.%s)", c.dir, e.Kind, e.ID, e.Kind)
			}
		}
	}
	return catalogs, nil
}

func (c catalog) kinds() []string {
	var kinds []string
	for _, e := range c.entries {
		if e.ID == "Kernel."+e.Kind {
			kinds = append(kinds, e.Kind)
		}
	}
	slices.Sort(kinds)
	return kinds
}

func generate(root, codesPath string, check bool) error {
	repo := os.DirFS(root)
	catalogs, err := declarations(repo)
	if err != nil {
		return err
	}
	ids := make(map[string]string)
	files := make(map[string][]byte)
	for _, c := range catalogs {
		if err := c.render(files); err != nil {
			return err
		}
		for _, e := range c.entries {
			ids[e.Code] = e.ID
		}
	}
	if err := removeObsolete(root, files, check); err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		if err := write(filepath.Join(root, file), files[file], check); err != nil {
			return err
		}
	}
	codes, err := json.MarshalIndent(slices.Sorted(maps.Keys(ids)), "", "  ")
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(ids, "", "  ")
	if err != nil {
		return err
	}
	if err := write(codesPath, append(codes, '\n'), check); err != nil {
		return err
	}
	return write(filepath.Join(filepath.Dir(codesPath), "errorIds.generated.json"), append(data, '\n'), check)
}

// Removing errors.yaml must also remove the corresponding registration.
func removeObsolete(root string, files map[string][]byte, check bool) error {
	for _, pattern := range []string{"plugins/*/api/errcodes/codes_gen.go", "plugins/*/errors_gen.go"} {
		found, err := fs.Glob(os.DirFS(root), pattern)
		if err != nil {
			return err
		}
		for _, name := range found {
			if files[name] != nil {
				continue
			}
			file := filepath.Join(root, name)
			old, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			if !bytes.HasPrefix(old, []byte(header)) {
				continue
			}
			if check {
				return fmt.Errorf("%s is obsolete, run go run ./cmd/gen-errcodes", file)
			}
			if err := os.Remove(file); err != nil {
				return err
			}
		}
	}
	return nil
}

func write(path string, data []byte, check bool) error {
	if !check {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o644)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, data) {
		return fmt.Errorf("%s is out of date, run go run ./cmd/gen-errcodes from the repository root", path)
	}
	return nil
}
