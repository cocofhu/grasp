// Package buildmanifest reads build-time feature and coding tool selections.
package buildmanifest

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const Default = "profiles/full.yaml"

// GatewayLinkPackage is the shared protocol module outside the server tree.
const GatewayLinkPackage = "link"

// ServerPluginDirs lists repository-relative Go plugin directories, including
// plugins omitted from a particular build selection.
func ServerPluginDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "plugins"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join("plugins", entry.Name())
		info, err := os.Stat(filepath.Join(root, dir))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s must be a directory", dir)
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

// RepositorySchemaProviders validates the complete schema fixture, independent
// of which plugins are linked into the current product.
func RepositorySchemaProviders(root string) ([]Plugin, error) {
	manifests, err := fs.Glob(os.DirFS(root), "plugins/*/plugin.yaml")
	if err != nil {
		return nil, err
	}
	g := graph{schemas: make(map[string]string)}
	plugins := make([]Plugin, 0, len(manifests))
	for _, file := range manifests {
		plugin, err := ReadPlugin(root, path.Base(path.Dir(file)))
		if err != nil {
			return nil, err
		}
		if err := g.addSchemas(plugin); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		plugins = append(plugins, plugin)
	}
	// A release build regenerates the fixture after pruning plugin sources.
	// Resolve the drawer against that tree before dropping schema-less Web.
	selectDrawer(plugins)
	return slices.DeleteFunc(plugins, func(p Plugin) bool { return len(p.Schemas) == 0 }), nil
}

var (
	pluginName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	toolID     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	dataID     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Selection struct {
	DataID            string              `yaml:"dataID"`
	CompatibleDataIDs []string            `yaml:"compatibleDataIDs"`
	Parts             map[string][]string `yaml:"parts"`
	Checks            string              `yaml:"checks"`
	Plugins           []string            `yaml:"plugins"`
	CodingTools       []string            `yaml:"codingTools"`
}

type Tool struct {
	Name   string `yaml:"name"`
	Group  string `yaml:"group"`
	Preset bool   `yaml:"preset"`
}

type Plugin struct {
	TenantProvider string   `yaml:"tenantProvider"`
	OwnsResources  bool     `yaml:"ownsResources"`
	Inputs         bool     `yaml:"inputs"`
	Public         []string `yaml:"public"`
	Shared         []string `yaml:"shared"`
	Service        bool     `yaml:"service"`

	Seeds       []string `yaml:"seeds"`
	Optional    []string `yaml:"optional"`
	Schemas     []string `yaml:"schemas"`
	Tables      []string `yaml:"tables"`
	Mount       bool     `yaml:"mount"`
	Extension   bool     `yaml:"extension"`
	Exports     []string `yaml:"exports"`
	Imports     []string `yaml:"imports"`
	Requires    []string `yaml:"requires"`
	Tools       []Tool   `yaml:"tools"`
	Routes      []string `yaml:"routes"`
	Parts       []string `yaml:"parts"`
	Name        string   `yaml:"name"`
	Version     string   `yaml:"version"`
	Description string   `yaml:"description"`
	Provides    []string `yaml:"provides"`
	Server      bool     `yaml:"server"`
	Web         bool     `yaml:"web"`
}

func Read(root, name string) (Selection, error) {
	if name == "" {
		name = Default
	}
	path, err := pathInRoot(root, name)
	if err != nil {
		return Selection{}, err
	}
	var selection Selection
	if err := readYAML(path, &selection); err != nil {
		return Selection{}, err
	}
	if selection.Plugins == nil {
		return Selection{}, fmt.Errorf("%s requires a plugins list", name)
	}
	if err := checkNames("plugin", selection.Plugins, pluginName.MatchString); err != nil {
		return Selection{}, err
	}
	if err := checkNames("coding tool", selection.CodingTools, toolID.MatchString); err != nil {
		return Selection{}, err
	}
	if selection.DataID != "" || len(selection.CompatibleDataIDs) != 0 {
		ids := append([]string{selection.DataID}, selection.CompatibleDataIDs...)
		if err := checkNames("data ID", ids, dataID.MatchString); err != nil {
			return Selection{}, err
		}
	}
	return selection, nil
}

func ReadPlugin(root, name string) (Plugin, error) {
	if !pluginName.MatchString(name) {
		return Plugin{}, fmt.Errorf("invalid plugin name %q", name)
	}
	file := filepath.Join("plugins", name, "plugin.yaml")
	path, err := pathInRoot(root, file)
	if err != nil {
		return Plugin{}, fmt.Errorf("locate %s: %w", file, err)
	}
	var plugin Plugin
	if err := readYAML(path, &plugin); err != nil {
		return Plugin{}, err
	}
	if plugin.Name != name || strings.TrimSpace(plugin.Version) == "" || strings.TrimSpace(plugin.Description) == "" || (!plugin.Server && !plugin.Web) {
		return Plugin{}, fmt.Errorf("%s requires its directory name, version, description and at least one implementation", file)
	}
	if err := checkNames("extension point", plugin.Provides, pluginName.MatchString); err != nil {
		return Plugin{}, err
	}
	valid := func(name string) bool {
		return filepath.IsLocal(name) && filepath.Clean(name) == name && name != "." && !strings.Contains(name, "/internal/")
	}
	if err := checkNames("public package", plugin.Public, valid); err != nil {
		return Plugin{}, err
	}
	if err := checkNames("shared package", plugin.Shared, func(name string) bool {
		return valid(name) && (strings.HasPrefix(name, "kernel/") || name == GatewayLinkPackage)
	}); err != nil {
		return Plugin{}, err
	}
	return plugin, nil
}

func (s Selection) LoadPlugins(root string) ([]Plugin, error) {
	// Product generation also runs after optional plugin sources are removed.
	// Only the root extension points are needed to select a build.
	var contract Architecture
	if err := readDeclaration(os.DirFS(root), "architecture.json", &contract); err != nil {
		return nil, err
	}
	plugins := make([]Plugin, 0, len(s.Plugins))
	for _, name := range s.Plugins {
		p, err := ReadPlugin(root, name)
		if err != nil {
			return nil, err
		}
		for _, seam := range p.Provides {
			if _, ok := contract.Seams[seam]; !ok {
				return nil, fmt.Errorf("plugin %q names unknown extension point %q", name, seam)
			}
		}
		plugins = append(plugins, p)
	}
	resolved, err := resolve(s, plugins)
	if err != nil {
		return nil, err
	}
	selectDrawer(resolved)
	return resolved, nil
}

// The picker works on its own. The drawer and its tables require Web.
func selectDrawer(plugins []Plugin) {
	if EmbedEnabled(plugins) {
		return
	}
	for i, p := range plugins {
		if p.Name == "page-harness" {
			plugins[i].Parts = nil
			plugins[i].Schemas = nil
			plugins[i].Tables = nil
		}
	}
}

// EmbedEnabled controls the drawer, its tables, HTTP routes and Web pages.
func EmbedEnabled(plugins []Plugin) bool {
	has := func(name string) bool {
		return slices.ContainsFunc(plugins, func(p Plugin) bool { return p.Name == name })
	}
	return has("web") && has("page-harness")
}

func checkNames(kind string, names []string, valid func(string) bool) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !valid(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate %s name %q", kind, name)
		}
		seen[name] = true
	}
	return nil
}

func pathInRoot(root, name string) (string, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(resolvedRoot, name)
	}
	resolvedName, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedName)
	if err != nil || !filepath.IsLocal(relative) {
		return "", fmt.Errorf("manifest %q must be inside the repository", name)
	}
	return resolvedName, nil
}

func readYAML(path string, out any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s must contain one YAML document", path)
	}
	return nil
}
