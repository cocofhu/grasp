package archguard

import (
	"fmt"
	"go/ast"
	"go/types"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"

	"golang.org/x/tools/go/packages"
)

type seamPackage struct {
	dir        string
	importPath string
	modulePath string
	owners     []string
}

type seamRole struct {
	name       string
	owner      string
	definition seamPackage
}

// Apply the same import restrictions to every declared tool adapter, including
// new plugins that do not yet appear in the repository's baseline.
func (m manifest) withToolProviders(plugins map[string]buildmanifest.Plugin) manifest {
	seam, ok := m.Seams["mcp-tools"]
	if !ok {
		return m
	}
	m.Seams = maps.Clone(m.Seams)
	seam.Providers = slices.Clone(seam.Providers)
	for _, name := range slices.Sorted(maps.Keys(plugins)) {
		dir := path.Join("plugins", name, "tools")
		if len(plugins[name].Tools) > 0 && !slices.Contains(seam.Providers, dir) {
			seam.Providers = append(seam.Providers, dir)
		}
	}
	m.Seams["mcp-tools"] = seam
	return m
}

func (m manifest) inspectSeams(root string, pkgs []*packages.Package, files []sourceFile, owners ownership) []finding {
	if len(m.Seams) == 0 {
		return nil
	}
	byDir, byImport := seamPackages(root, pkgs, files, owners)
	definitions, providers, findings := m.seamRoles(byDir)
	for _, pkg := range pkgs {
		current := byImport[pkg.PkgPath]
		for _, file := range pkg.Syntax {
			filename := within(root, pkg.Fset.Position(file.Package).Filename)
			owner := owners.files[filename]
			if owner == "" {
				continue
			}
			for _, spec := range file.Imports {
				importPath, _ := strconv.Unquote(spec.Path.Value)
				problem := m.checkSeamImport(current, owner, importPath, byImport, providers)
				if problem != "" {
					findings = append(findings, finding{rule: seamRule, location: filename, detail: problem})
				}
			}
			findings = append(findings, m.registryUses(filename, owner, file, pkg.TypesInfo, definitions)...)
		}
	}
	return findings
}

func seamPackages(root string, pkgs []*packages.Package, files []sourceFile, owners ownership) (map[string]seamPackage, map[string]seamPackage) {
	packageOwners := make(map[string]map[string]bool)
	for _, file := range files {
		dir := path.Dir(file.path)
		if packageOwners[dir] == nil {
			packageOwners[dir] = make(map[string]bool)
		}
		packageOwners[dir][owners.files[file.path]] = true
	}
	byDir := make(map[string]seamPackage)
	byImport := make(map[string]seamPackage)
	for _, pkg := range pkgs {
		for _, file := range pkg.GoFiles {
			dir := path.Dir(within(root, file))
			moduleOwners, ok := packageOwners[dir]
			if !ok {
				continue
			}
			entry := seamPackage{dir: dir, importPath: pkg.PkgPath, owners: slices.Sorted(maps.Keys(moduleOwners))}
			if pkg.Module != nil {
				entry.modulePath = pkg.Module.Path
			}
			byDir[dir] = entry
			byImport[pkg.PkgPath] = entry
			break
		}
	}
	return byDir, byImport
}

func (m manifest) seamRoles(byDir map[string]seamPackage) (map[string]seamRole, map[string]seamRole, []finding) {
	definitions := make(map[string]seamRole)
	providers := make(map[string]seamRole)
	registered := make(map[string]string)
	var findings []finding
	for _, name := range slices.Sorted(maps.Keys(m.Seams)) {
		location := "architecture.json#seams." + name
		add := func(detail string) {
			findings = append(findings, finding{rule: seamRule, location: location, detail: detail})
		}
		if strings.TrimSpace(name) == "" {
			add("give the seam a name")
		}
		resolve := func(role, dir string) (seamPackage, bool) {
			if !fs.ValidPath(dir) || dir == "." || strings.ContainsAny(dir, "\\*?[") {
				add(fmt.Sprintf("%s %q must be a server-relative Go package directory", role, dir))
				return seamPackage{}, false
			}
			info, ok := byDir[dir]
			if !ok {
				add(fmt.Sprintf("%s package %q does not exist", role, dir))
				return seamPackage{}, false
			}
			if len(info.owners) != 1 || info.owners[0] == "" {
				add(fmt.Sprintf("%s package %q must belong to exactly one module", role, dir))
				return seamPackage{}, false
			}
			if earlier, ok := registered[dir]; ok {
				add(fmt.Sprintf("%s package %q is already registered by seam %s", role, dir, earlier))
				return seamPackage{}, false
			}
			registered[dir] = name
			return info, true
		}
		entry := m.Seams[name]
		definition, valid := resolve("definition", entry.Definition)
		if len(entry.Providers) == 0 {
			add("declare at least one provider package")
		}
		var role seamRole
		if valid {
			role = seamRole{name: name, owner: definition.owners[0], definition: definition}
			definitions[definition.importPath] = role
		}
		for _, dir := range entry.Providers {
			if provider, ok := resolve("provider", dir); ok && valid {
				providers[provider.importPath] = role
			}
		}
	}
	return definitions, providers, findings
}

func (m manifest) checkSeamImport(current seamPackage, owner, importPath string, byImport map[string]seamPackage, providers map[string]seamRole) string {
	target, local := byImport[importPath]
	targetProvider, isProvider := providers[importPath]
	if role, provider := providers[current.importPath]; provider {
		switch {
		case !isProvider && importPath == role.definition.importPath:
			return ""
		case !isProvider && local && m.platformPackage(target):
			return ""
		case !local && !serverImport(current.modulePath, importPath):
			return "" // Standard library or an external module.
		}
		dependency := importPath
		if local {
			dependency = target.dir
		}
		return fmt.Sprintf("seam %s provider %s cannot import %s", role.name, current.dir, dependency)
	}
	if isProvider && owner != targetProvider.owner && m.Modules[owner].Layer != "root" {
		return fmt.Sprintf("seam %s provider %s may only be imported by %s or root", targetProvider.name, target.dir, targetProvider.owner)
	}
	return ""
}

func (m manifest) platformPackage(pkg seamPackage) bool {
	for _, owner := range pkg.owners {
		if m.Modules[owner].Layer != "platform" {
			return false
		}
	}
	return len(pkg.owners) != 0
}

func serverImport(modulePath, importPath string) bool {
	return modulePath != "" && (importPath == modulePath || strings.HasPrefix(importPath, modulePath+"/"))
}

func (m manifest) registryUses(filename, owner string, file *ast.File, info *types.Info, definitions map[string]seamRole) []finding {
	var findings []finding
	for _, decl := range file.Decls {
		fn, function := decl.(*ast.FuncDecl)
		explicit := function && (fn.Name.Name != "init" || fn.Recv != nil)
		ast.Inspect(decl, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method, ok := info.Uses[selector.Sel].(*types.Func)
			if !ok || !registryRegister(method) {
				return true
			}
			role, registered := definitions[method.Pkg().Path()]
			if !registered {
				return true
			}
			var detail string
			switch {
			case !explicit:
				detail = fmt.Sprintf("seam %s Registry.Register is not allowed in init or package-level initialization", role.name)
			case m.Modules[owner].Layer == "root", owner == role.owner && path.Base(filename) == "module.go":
				return true
			default:
				detail = fmt.Sprintf("seam %s Registry.Register must be called from the composition root or %s/module.go", role.name, role.owner)
			}
			findings = append(findings, finding{rule: seamRule, location: filename, detail: detail})
			return true
		})
	}
	return findings
}

func registryRegister(method *types.Func) bool {
	if method.Name() != "Register" || method.Pkg() == nil {
		return false
	}
	recv := method.Signature().Recv()
	return recv != nil && typeID(recv.Type()) == method.Pkg().Path()+".Registry"
}
