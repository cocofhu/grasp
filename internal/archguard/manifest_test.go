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

type module struct {
	Doc     string   `json:"doc"`
	Layer   string   `json:"layer"`
	Context string   `json:"context"`
	Summary string   `json:"summary"`
	Paths   []string `json:"paths"`
	Routes  []string `json:"routes,omitempty"`
	Tables  []string `json:"tables"`
	Deps    []string `json:"deps"`
}

type seam struct {
	Definition string   `json:"definition"`
	Providers  []string `json:"providers"`
	Config     string   `json:"config"`
}

type manifest struct {
	Layers      []string          `json:"layers"`
	UnitsOfWork []string          `json:"unitsOfWork"`
	Seams       map[string]seam   `json:"seams"`
	Modules     map[string]module `json:"modules"`
}

func readJSON(fsys fs.FS, filename string, out any) error {
	data, err := fs.ReadFile(fsys, filename)
	if err != nil {
		return err
	}
	return decodeJSON(filename, data, out)
}

// readManifest decodes the merged module manifest of the server directory fsys.
func readManifest(fsys fs.FS, out any) error {
	data, err := buildmanifest.ModulesJSON(fsys, ".")
	if err != nil {
		return err
	}
	return decodeJSON("modules.json", data, out)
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

type pathRule struct {
	pattern string
	owner   string
	isGlob  bool
	isDir   bool
}

func (r pathRule) rank(filename string) int {
	switch {
	case r.isDir && path.Dir(filename) == r.pattern:
		return 1
	case r.isGlob:
		if matched, _ := path.Match(r.pattern, filename); matched {
			return 2 + len(r.pattern)
		}
	case r.pattern == filename:
		return int(^uint(0) >> 1)
	}
	return 0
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
		add("modules.json", fmt.Sprintf("layers must be %v in this order", layers))
	}
	if m.UnitsOfWork == nil {
		add("modules.json", "declare unitsOfWork as an array")
	}
	var rules []pathRule
	routeOwners := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(m.Modules)) {
		mod := m.Modules[name]
		location := "modules.json#" + name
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
		for _, pattern := range mod.Paths {
			rule, err := resolvePath(fsys, name, pattern, sources)
			if err != nil {
				add(location, err.Error())
				continue
			}
			rules = append(rules, rule)
		}
	}
	for _, table := range knownTables {
		if owners.tables[table.name] == "" {
			add("modules.json", "assign table "+table.name+" to its owning module")
		}
	}
	assignSourceOwners(sources, rules, owners.files, add)
	return owners, findings
}

func recordTableOwners(name string, tables []string, known map[string]bool, owners map[string]string, add func(string, string)) {
	location := "modules.json#" + name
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
	location := "modules.json#" + name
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

func assignSourceOwners(sources []sourceFile, rules []pathRule, owners map[string]string, add func(string, string)) {
	for _, source := range sources {
		bestRank := 0
		var matches []pathRule
		for _, candidate := range rules {
			rank := candidate.rank(source.path)
			if rank > bestRank {
				bestRank = rank
				matches = matches[:0]
			}
			if rank > 0 && rank == bestRank {
				matches = append(matches, candidate)
			}
		}
		switch len(matches) {
		case 0:
			add(source.path, "assign this file to one module in modules.json")
		case 1:
			owners[source.path] = matches[0].owner
		default:
			add(source.path, fmt.Sprintf("paths %q (%s) and %q (%s) have equal precedence; choose one owner",
				matches[0].pattern, matches[0].owner, matches[1].pattern, matches[1].owner))
		}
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

func resolvePath(fsys fs.FS, owner, pattern string, sources []sourceFile) (pathRule, error) {
	rule := pathRule{pattern: pattern, owner: owner, isGlob: strings.ContainsAny(pattern, "*?[")}
	if !fs.ValidPath(pattern) || pattern == "." || strings.ContainsRune(pattern, '\\') {
		return rule, fmt.Errorf("invalid path %q; use a path relative to server", pattern)
	}
	if rule.isGlob {
		if path.Dir(pattern) != "internal/services" || !strings.HasSuffix(pattern, ".go") {
			return rule, fmt.Errorf("wildcard %q is allowed only for Go files under internal/services", pattern)
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return rule, fmt.Errorf("invalid wildcard %q: %w", pattern, err)
		}
		for _, source := range sources {
			if rule.rank(source.path) > 0 {
				return rule, nil
			}
		}
		return rule, fmt.Errorf("wildcard %q matches no production Go files", pattern)
	}
	info, err := fs.Stat(fsys, pattern)
	if err != nil {
		return rule, fmt.Errorf("path %q does not exist: %w", pattern, err)
	}
	rule.isDir = info.IsDir()
	if !rule.isDir && (!strings.HasSuffix(pattern, ".go") || strings.HasSuffix(pattern, "_test.go")) {
		return rule, fmt.Errorf("path %q must be a package directory or non-test Go file", pattern)
	}
	return rule, nil
}
