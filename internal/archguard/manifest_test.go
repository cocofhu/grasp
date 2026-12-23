package archguard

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
	"unicode"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const packageLineBudget = 6000

var layers = []string{"platform", "domain", "app", "entry", "root"}

type module = buildmanifest.Module
type seam = buildmanifest.Seam
type manifest buildmanifest.Architecture

func readJSON(fsys fs.FS, filename string, out any) error {
	data, err := fs.ReadFile(fsys, filename)
	if err != nil {
		return err
	}
	return decodeJSON(filename, data, out)
}

func readManifest(fsys fs.FS, out *manifest) error {
	a, err := buildmanifest.ReadArchitecture(fsys)
	*out = manifest(a)
	return err
}

func (m manifest) packageOwner(dir string) string {
	return buildmanifest.Architecture(m).PackageOwner(dir)
}

func decodeJSON(filename string, data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", filename, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("%s: expected one JSON value", filename)
	}
	return nil
}

type sourceFile struct {
	path  string
	lines int
}

func inventory(fsys fs.FS) ([]sourceFile, error) {
	var files []sourceFile
	err := fs.WalkDir(fsys, ".", func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if filename == "." || strings.HasPrefix(filename, "internal/") || strings.HasPrefix(filename, "cmd/") ||
				filename == "internal" || filename == "cmd" || filename == "kernel" || strings.HasPrefix(filename, "kernel/") {
				if entry.Name() != "testdata" && entry.Name() != "vendor" {
					return nil
				}
			}
			return fs.SkipDir
		}
		if !strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, "_test.go") {
			return nil
		}
		file, err := readSourceFile(fsys, filename)
		if err != nil {
			return err
		}
		files = append(files, file)
		return nil
	})
	return files, err
}

func readSourceFile(filesystem fs.FS, filename string) (sourceFile, error) {
	data, err := fs.ReadFile(filesystem, filename)
	if err != nil {
		return sourceFile{}, err
	}
	lines := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lines++
	}
	return sourceFile{filename, lines}, nil
}

type tableInfo struct {
	name   string
	sql    string
	typeID string
}

type ownership struct {
	files  map[string]string
	tables map[string]string
}

func (m manifest) resolve(fsys fs.FS, sources []sourceFile, knownTables []tableInfo) (ownership, []finding) {
	owners := ownership{files: make(map[string]string), tables: make(map[string]string)}
	known := make(map[string]bool)
	for _, table := range knownTables {
		known[table.name] = true
	}
	var findings []finding
	add := func(location, detail string) {
		findings = append(findings, finding{rule: coverageRule, location: location, detail: detail})
	}
	if !slices.Equal(m.Layers, layers) {
		add("architecture.json", fmt.Sprintf("layers must be %v in this order", layers))
	}
	if m.UnitsOfWork == nil {
		add("architecture.json", "declare unitsOfWork as an array")
	}
	routeOwners := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(m.Modules)) {
		mod := m.Modules[name]
		location := "architecture.json#" + name
		if mod.Layer != "testkit" && !slices.Contains(layers, mod.Layer) {
			add(location, "unknown layer "+mod.Layer)
		}
		if (mod.Layer != "testkit" && strings.TrimSpace(mod.Context) == "") || strings.TrimSpace(mod.Summary) == "" {
			add(location, "give the module a context and summary")
		}
		for _, dependency := range mod.Deps {
			if _, ok := m.Modules[dependency]; !ok || dependency == name {
				add(location, "invalid declared dependency "+dependency)
			}
		}
		recordTableOwners(name, mod.Tables, known, owners.tables, add)
		recordRouteOwners(name, mod.Routes, routeOwners, add)
	}
	for _, dir := range slices.Sorted(maps.Keys(m.Packages)) {
		if entry, err := fs.Stat(fsys, dir); err != nil || !entry.IsDir() {
			add("architecture.json#"+m.Packages[dir], fmt.Sprintf("package directory %q does not exist", dir))
		}
	}
	for _, table := range knownTables {
		if owners.tables[table.name] == "" {
			add("architecture.json", "assign table "+table.name+" to its owning module")
		}
	}
	for _, file := range sources {
		if owner := m.packageOwner(path.Dir(file.path)); owner != "" {
			owners.files[file.path] = owner
		} else {
			add(file.path, "assign this package to one module in architecture.json")
		}
	}
	return owners, findings
}

func recordTableOwners(name string, tables []string, known map[string]bool, owners map[string]string, add func(string, string)) {
	location := "architecture.json#" + name
	for _, table := range tables {
		if !known[table] {
			add(location, "unknown table "+table)
		}
		if other := owners[table]; other != "" {
			add(location, fmt.Sprintf("table %s already belongs to %s", table, other))
		}
		owners[table] = name
	}
}

func recordRouteOwners(name string, prefixes []string, routeOwners map[string]string, add func(string, string)) {
	location := "architecture.json#" + name
	for _, prefix := range prefixes {
		shape, err := routePrefixShape(prefix)
		if err != nil {
			add(location, err.Error())
			continue
		}
		if owner, exists := routeOwners[shape]; exists {
			add(location, fmt.Sprintf("route prefix %q duplicates a prefix in %s", prefix, owner))
			continue
		}
		routeOwners[shape] = name
	}
}

// Parameter names do not distinguish patterns that match the same Gin routes.
func routePrefixShape(prefix string) (string, error) {
	if prefix == "/" {
		return prefix, nil
	}
	relative, absolute := strings.CutPrefix(prefix, "/")
	directory := strings.TrimSuffix(relative, "/")
	if !absolute || directory == "." || !fs.ValidPath(directory) ||
		strings.ContainsAny(prefix, "?#{}\\") || strings.IndexFunc(prefix, unicode.IsSpace) >= 0 {
		return "", fmt.Errorf("invalid route prefix %q, use an absolute Gin path", prefix)
	}
	segments := strings.Split(relative, "/")
	for i, segment := range segments {
		wildcard := strings.IndexAny(segment, ":*")
		if wildcard < 0 {
			continue
		}
		name := segment[wildcard+1:]
		if name == "" || strings.ContainsAny(name, ":*") {
			return "", fmt.Errorf("invalid route parameter in %q", prefix)
		}
		if segment[wildcard] == '*' && (wildcard != 0 || i != len(segments)-1) {
			return "", fmt.Errorf("catch-all in route prefix %q must be its last segment", prefix)
		}
		segments[i] = segment[:wildcard+1]
	}
	return "/" + strings.Join(segments, "/"), nil
}
