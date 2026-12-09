package archguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const pluginImportPrefix = "github.com/cocofhu/grasp/plugins/"
const coreImportPrefix = "github.com/cocofhu/grasp/"

// Every plugin implements the plugin contract, so it may always import it.
const pluginContract = "internal/plugin"

// architectureFS retains the server-relative paths in modules.json and opens
// repository-relative paths for Go packages owned by built-in plugins.
type architectureFS struct {
	server     fs.FS
	repository fs.FS
}

func (a architectureFS) Open(name string) (fs.File, error) {
	if strings.HasPrefix(name, "plugins/") {
		return a.repository.Open(name)
	}
	return a.server.Open(name)
}

func architectureSources(root string) (architectureFS, []sourceFile, []string, map[string]buildmanifest.Plugin, error) {
	project := filepath.Dir(root)
	filesystem := architectureFS{os.DirFS(root), os.DirFS(project)}
	files, err := inventory(filesystem.server)
	if err != nil {
		return filesystem, nil, nil, nil, err
	}
	dirs, err := buildmanifest.ServerPluginDirs(project)
	if err != nil {
		return filesystem, nil, nil, nil, err
	}
	var patterns []string
	plugins := make(map[string]buildmanifest.Plugin)
	for _, dir := range dirs {
		name := filepath.Base(filepath.Dir(dir))
		directory := filepath.ToSlash(dir)
		sources, err := pluginSources(filesystem.repository, directory)
		if err != nil {
			return filesystem, nil, nil, nil, err
		}
		if len(sources) == 0 {
			continue
		}
		plugin, err := buildmanifest.ReadPlugin(project, name)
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
			}
		}
	}
	return findings
}

func (m manifest) pluginImportProblem(filename, name string, external bool, importPath string, plugins map[string]buildmanifest.Plugin) string {
	if target, builtin := strings.CutPrefix(importPath, pluginImportPrefix); builtin {
		imported, child, _ := strings.Cut(target, "/")
		if external && name == imported {
			return ""
		}
		if !external && child == "" && (filename == "cmd/server/plugins_gen.go" || filename == "internal/plugintest/registry_gen.go") {
			return ""
		}
		return fmt.Sprintf("plugin %s may only be imported inside its own plugin or from a generated registration", imported)
	}
	if core, local := strings.CutPrefix(importPath, coreImportPrefix); external && local {
		if core == pluginContract {
			return ""
		}
		for _, mod := range plugins[name].CoreModules {
			for _, api := range m.Modules[mod].Paths {
				if path.Base(api) == "api" && core == api {
					return ""
				}
			}
		}
		return fmt.Sprintf("plugin %s must use a declared core API to import %s", name, core)
	}
	return ""
}
