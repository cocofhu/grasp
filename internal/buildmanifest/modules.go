package buildmanifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
)

// Architecture is shared by product selection, architecture and documentation
// checks. Only the repository can define global policy and extension points.
type Architecture struct {
	Layers      []string          `json:"layers"`
	UnitsOfWork []string          `json:"unitsOfWork"`
	Seams       map[string]Seam   `json:"seams"`
	Modules     map[string]Module `json:"modules"`
	Packages    map[string]string `json:"packages"`
}

type Seam struct {
	Definition string   `json:"definition"`
	Providers  []string `json:"providers"`
	Config     string   `json:"config"`
}

type Module struct {
	Dir     string   `json:"dir"`
	Layer   string   `json:"layer"`
	Context string   `json:"context"`
	Summary string   `json:"summary"`
	Routes  []string `json:"routes"`
	Deps    []string `json:"deps"`

	// Computed by the checks from registered Go types.
	Tables []string `json:"-"`
}

func readDeclaration(repo fs.FS, filename string, out any) error {
	data, err := fs.ReadFile(repo, filename)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("%s: expected a single JSON object", filename)
	}
	return nil
}

// ReadArchitecture resolves paths against the file that declares them.
// Load all plugins before resolving cross-plugin owners, even in a minimal build.
func ReadArchitecture(repo fs.FS) (Architecture, error) {
	var a Architecture
	if err := readDeclaration(repo, "architecture.json", &a); err != nil {
		return Architecture{}, err
	}
	modules, packages := a.Modules, a.Packages
	a.Modules = make(map[string]Module)
	a.Packages = make(map[string]string)
	if err := a.add(".", modules, packages); err != nil {
		return Architecture{}, err
	}
	files, err := fs.Glob(repo, "plugins/*/architecture.json")
	if err != nil {
		return Architecture{}, err
	}
	for _, file := range files {
		var local struct {
			Assembly []string          `json:"assembly"`
			Modules  map[string]Module `json:"modules"`
			Packages map[string]string `json:"packages"`
		}
		if err := readDeclaration(repo, file, &local); err != nil {
			return Architecture{}, err
		}
		// Plugins may declare their own composition entry points. They cannot
		// add dependencies to other consumers or grant access to another owner.
		const compositionRoot = "root"
		for _, name := range local.Assembly {
			root, ok := a.Modules[compositionRoot]
			_, owned := local.Modules[name]
			if !ok || root.Layer != compositionRoot || !owned || slices.Contains(root.Deps, name) {
				return Architecture{}, fmt.Errorf("%s: invalid or duplicate assembly module %q", file, name)
			}
			root.Deps = append(root.Deps, name)
			a.Modules[compositionRoot] = root
		}
		if err := a.add(path.Dir(file), local.Modules, local.Packages); err != nil {
			return Architecture{}, err
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(a.Packages)) {
		name := a.Packages[dir]
		if _, ok := a.Modules[name]; !ok {
			return Architecture{}, fmt.Errorf("%s: unknown module %q", dir, name)
		}
	}
	return a, nil
}

func (a Architecture) add(base string, modules map[string]Module, packages map[string]string) error {
	for name, mod := range modules {
		if _, ok := a.Modules[name]; ok || !pluginName.MatchString(name) {
			return fmt.Errorf("%s/architecture.json: invalid or duplicate module %q", base, name)
		}
		if !validDirectory(mod.Dir) {
			return fmt.Errorf("%s: invalid module directory %q", name, mod.Dir)
		}
		mod.Dir = path.Join(base, mod.Dir)
		if err := a.assign(mod.Dir, name); err != nil {
			return err
		}
		a.Modules[name] = mod
	}
	for local, name := range packages {
		if !validDirectory(local) {
			return fmt.Errorf("%s: invalid package %q", base, local)
		}
		if err := a.assign(path.Join(base, local), name); err != nil {
			return err
		}
	}
	return nil
}

func validDirectory(dir string) bool {
	return fs.ValidPath(dir) && !strings.ContainsAny(dir, "\\*?[")
}

func (a Architecture) assign(dir, name string) error {
	if prev, ok := a.Packages[dir]; ok {
		return fmt.Errorf("duplicate ownership of %s by %s and %s", dir, prev, name)
	}
	a.Packages[dir] = name
	return nil
}

// PackageOwner returns the exact package override or the nearest enclosing module.
// A package assigned to the composition root does not grant that privilege to its children.
func (a Architecture) PackageOwner(dir string) string {
	if name, ok := a.Packages[dir]; ok {
		return name
	}
	for parent := path.Dir(dir); parent != "." && parent != "/"; parent = path.Dir(parent) {
		if name, ok := a.Packages[parent]; ok && a.Modules[name].Dir == parent {
			return name
		}
	}
	return ""
}
