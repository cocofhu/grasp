// Package buildmanifest reads build-time feature and coding tool selections.
package buildmanifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const Default = "profiles/full.yaml"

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
	var providers []Plugin
	for _, file := range manifests {
		plugin, err := ReadPlugin(root, path.Base(path.Dir(file)))
		if err != nil {
			return nil, err
		}
		if err := g.addSchemas(plugin); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if len(plugin.Schemas) > 0 {
			providers = append(providers, plugin)
		}
	}
	return providers, nil
}

var (
	pluginName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	toolID     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

type Selection struct {
	Parts       map[string][]string `yaml:"parts"`
	Checks      string              `yaml:"checks"`
	Plugins     []string            `yaml:"plugins"`
	CodingTools []string            `yaml:"codingTools"`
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
	Platform       []string `yaml:"platform"`
	Service        bool     `yaml:"service"`

	Seeds       []string `yaml:"seeds"`
	Optional    []string `yaml:"optional"`
	Schemas     []string `yaml:"schemas"`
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
	CoreModules []string `yaml:"coreModules"`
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
	if err := checkNames("core module", plugin.CoreModules, pluginName.MatchString); err != nil {
		return Plugin{}, err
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
	if err := checkNames("platform package", plugin.Platform, func(name string) bool { return valid(name) && !strings.HasPrefix(name, "plugins/") }); err != nil {
		return Plugin{}, err
	}
	return plugin, nil
}

func (s Selection) LoadPlugins(root string) ([]Plugin, error) {
	var contract struct {
		Modules map[string]json.RawMessage `json:"modules"`
		Seams   map[string]json.RawMessage `json:"seams"`
	}
	data, err := ModulesJSON(os.DirFS(root), ".")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		return nil, fmt.Errorf("decode the module manifests: %w", err)
	}
	plugins := make([]Plugin, 0, len(s.Plugins))
	for _, name := range s.Plugins {
		p, err := ReadPlugin(root, name)
		if err != nil {
			return nil, err
		}
		for _, module := range p.CoreModules {
			if _, ok := contract.Modules[module]; !ok {
				return nil, fmt.Errorf("plugin %q names unknown core module %q", name, module)
			}
		}
		for _, seam := range p.Provides {
			if _, ok := contract.Seams[seam]; !ok {
				return nil, fmt.Errorf("plugin %q names unknown extension point %q", name, seam)
			}
		}
		plugins = append(plugins, p)
	}
	return resolve(s, plugins)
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
