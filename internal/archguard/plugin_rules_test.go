package archguard

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const pluginImportPrefix = "github.com/cocofhu/grasp/plugins/"
const coreImportPrefix = "github.com/cocofhu/grasp/"

// pluginPlatformPackages are the platform packages every plugin may import:
// the plugin contract, API errors, language tags, the prompt catalog and the
// conversation wire types. Other core packages are
// reached through the api package of a module declared in coreModules, or the
// definition of a seam declared in provides.
var pluginPlatformPackages = []string{
	"internal/plugin", "internal/apperr", "internal/lang", "internal/prompts", "internal/conversationwire",
}

func architectureSources(root string) (fs.FS, []sourceFile, []string, map[string]buildmanifest.Plugin, error) {
	filesystem := os.DirFS(root)
	files, err := inventory(filesystem)
	if err != nil {
		return filesystem, nil, nil, nil, err
	}
	dirs, err := buildmanifest.ServerPluginDirs(root)
	if err != nil {
		return filesystem, nil, nil, nil, err
	}
	var patterns []string
	plugins := make(map[string]buildmanifest.Plugin)
	for _, dir := range dirs {
		name := filepath.Base(dir)
		directory := filepath.ToSlash(dir)
		sources, err := pluginSources(filesystem, directory)
		if err != nil {
			return filesystem, nil, nil, nil, err
		}
		if len(sources) == 0 {
			continue
		}
		plugin, err := buildmanifest.ReadPlugin(root, name)
		if err != nil {
			return filesystem, nil, nil, nil, err
		}
		if !plugin.Server {
			return filesystem, nil, nil, nil, fmt.Errorf("%s contains Go production files but is not a server plugin", directory)
		}
		files = append(files, sources...)
		patterns = append(patterns, pluginImportPrefix+name+"/...")
		plugins[name] = plugin
	}
	return filesystem, files, patterns, plugins, nil
}

func pluginSources(repository fs.FS, directory string) ([]sourceFile, error) {
	var sources []sourceFile
	if _, err := fs.Stat(repository, directory); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	err := fs.WalkDir(repository, directory, func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" || entry.Name() == "vendor" {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(filename, ".go") && !strings.HasSuffix(filename, "_test.go") {
			file, err := readSourceFile(repository, filename)
			if err != nil {
				return err
			}
			sources = append(sources, file)
		}
		return nil
	})
	return sources, err
}

func (m manifest) inspectPluginImports(root string, pkgs []*packages.Package, plugins map[string]buildmanifest.Plugin) []finding {
	var findings []finding
	used := make(map[string]map[string]bool)
	for _, pkg := range pkgs {
		local, external := strings.CutPrefix(pkg.PkgPath, pluginImportPrefix)
		plugin, _, _ := strings.Cut(local, "/")
		for _, file := range pkg.Syntax {
			filename := within(root, pkg.Fset.Position(file.Package).Filename)
			for _, spec := range file.Imports {
				importPath, _ := strconv.Unquote(spec.Path.Value)
				if message := m.pluginImportProblem(filename, plugin, external, importPath, plugins); message != "" {
					findings = append(findings, finding{rule: pluginRule, location: filename, detail: message})
				}
				if core, ok := strings.CutPrefix(importPath, coreImportPrefix); external && ok {
					if used[plugin] == nil {
						used[plugin] = make(map[string]bool)
					}
					used[plugin][core] = true
				}
			}
		}
	}
	return append(findings, m.unusedPluginModules(plugins, used)...)
}

// unusedPluginModules reports core modules a plugin declares but never
// imports, so coreModules stays an accurate list of what the plugin uses.
func (m manifest) unusedPluginModules(plugins map[string]buildmanifest.Plugin, used map[string]map[string]bool) []finding {
	var findings []finding
	for _, name := range slices.Sorted(maps.Keys(plugins)) {
		for _, mod := range plugins[name].CoreModules {
			if !slices.ContainsFunc(m.moduleAPIs(mod), func(api string) bool { return used[name][api] }) {
				findings = append(findings, finding{rule: pluginRule, location: "plugins/" + name + "/plugin.yaml",
					detail: fmt.Sprintf("plugin %s declares core module %s but imports none of its api packages; remove it from coreModules", name, mod)})
			}
		}
	}
	return findings
}

func (m manifest) moduleAPIs(mod string) []string {
	var apis []string
	for _, p := range m.Modules[mod].Paths {
		if apiPackage(p) {
			apis = append(apis, p)
		}
	}
	return apis
}

func (m manifest) pluginImportProblem(filename, name string, external bool, importPath string, plugins map[string]buildmanifest.Plugin) string {
	if target, builtin := strings.CutPrefix(importPath, pluginImportPrefix); builtin {
		return m.checkPluginImport(filename, name, external, target, plugins)
	}
	if core, local := strings.CutPrefix(importPath, coreImportPrefix); external && local {
		return m.checkCoreImport(name, core, plugins[name])
	}
	return ""
}

func (m manifest) checkCoreImport(name, core string, source buildmanifest.Plugin) string {
	if slices.Contains(source.Platform, core) && (slices.Contains(m.Modules["platform"].Paths, core) || core == "link") {
		return ""
	}
	if slices.Contains(pluginPlatformPackages, core) {
		return ""
	}
	for _, mod := range source.CoreModules {
		if slices.Contains(m.moduleAPIs(mod), core) || apiPackage(core) && slices.Contains(m.Modules[mod].Paths, core) {
			return ""
		}
	}
	for _, seam := range source.Provides {
		if m.Seams[seam].Definition == core {
			return ""
		}
	}
	return fmt.Sprintf("plugin %s must use a declared core API to import %s; "+
		"declare the owning module in coreModules or the seam in provides", name, core)
}

func (m manifest) checkPluginImport(filename, name string, external bool, target string, plugins map[string]buildmanifest.Plugin) string {
	imported, child, _ := strings.Cut(target, "/")
	if external && name == imported {
		return ""
	}
	targetPlugin := plugins[imported]
	if slices.Contains(m.Modules["testkit"].Paths, path.Dir(filename)) && child != "" && !slices.Contains(strings.Split(child, "/"), "internal") {
		return ""
	}
	if filename == "cmd/grasp/services_gen.go" && !external && child == "" && targetPlugin.Service {
		return ""
	}
	if (child == "schema" || strings.HasSuffix(child, "/schema")) && slices.Contains(targetPlugin.Schemas, strings.TrimSuffix("plugins/"+target, "/schema")) && (filename == "internal/serverschema/tables_gen.go" || filename == "internal/databasetest/tables.go") {
		return ""
	}
	if slices.Contains(targetPlugin.Public, child) && (!external || slices.Contains(plugins[name].Requires, imported) || slices.Contains(plugins[name].Platform, "plugins/"+target)) {
		return ""
	}
	if filename == "plugins/mcp/host/tools_gen.go" && name == "mcp" && child == "tools" && len(targetPlugin.Tools) != 0 {
		return ""
	}
	if filename == "plugins/http/router/mounts_gen.go" && name == "http" && child == "routes" && plugins[imported].Mount {
		return ""
	}
	part, isPart := strings.CutPrefix(child, "parts/")
	entry := child == "" || isPart && slices.Contains(plugins[imported].Parts, part)
	if !external && entry && (filename == "cmd/grasp/plugins_gen.go" || filename == "internal/plugintest/registry_gen.go") {
		return ""
	}
	return fmt.Sprintf("plugin %s may only be imported inside its own plugin or from a generated registration", imported)
}
