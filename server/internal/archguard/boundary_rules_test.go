package archguard

import (
	"fmt"
	"go/types"
	"maps"
	"path"
	"slices"
	"strings"
)

const (
	apiImportRule  rule = "api imports"
	connectionRule rule = "raw connections"
)

// usedDependencies records the modules each module references in production code.
type usedDependencies map[string]map[string]bool

func (u usedDependencies) add(from, to string) {
	if u[from] == nil {
		u[from] = make(map[string]bool)
	}
	u[from][to] = true
}

// boundaryFindings checks one cross-module reference from filename to obj,
// which is declared in declFile and owned by module to.
func (m manifest) boundaryFindings(filename, from, to, declFile string, obj types.Object) []finding {
	var findings []finding
	source, target := m.Modules[from], m.Modules[to]
	fromDir, declDir := path.Dir(filename), path.Dir(declFile)
	// Same-package references are not imports, and the seam rule already
	// limits what providers import and who imports them.
	exempt := source.Layer == "root" || source.Layer == "testkit" || fromDir == declDir ||
		m.seamProvider(fromDir) || m.seamProvider(declDir)
	if !exempt && target.Layer == "domain" && !apiPackage(declDir) {
		findings = append(findings, finding{
			rule: apiImportRule, key: "api: " + fromDir + " -> " + declDir, location: filename,
			detail: fmt.Sprintf("%s (%s) uses %s of module %s outside its api package; call that module's api",
				fromDir, from, declDir, to),
		})
	}
	return findings
}

// connectionFinding reports a call to database.Handle.Connection, which
// bypasses the caller's transaction, outside the database package.
func connectionFinding(filename, declFile string, obj types.Object) (finding, bool) {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Name() != "Connection" || fn.Signature().Recv() == nil {
		return finding{}, false
	}
	if !strings.HasSuffix(typeID(fn.Signature().Recv().Type()), "/internal/database.Handle") ||
		path.Dir(filename) == path.Dir(declFile) {
		return finding{}, false
	}
	return finding{
		rule: connectionRule, key: "connection: " + filename, location: filename,
		detail: "calls database.Handle.Connection, which ignores the caller's transaction; use Handle.For(ctx)",
	}, true
}

func (m manifest) seamProvider(dir string) bool {
	for _, s := range m.Seams {
		if slices.Contains(s.Providers, dir) {
			return true
		}
	}
	return false
}

func apiPackage(dir string) bool {
	return slices.Contains(strings.Split(dir, "/"), "api")
}

// unusedDependencies reports declared dependencies that production code never
// references. It needs a scan of every module's packages.
func (m manifest) unusedDependencies(used usedDependencies) []finding {
	var findings []finding
	for _, name := range slices.Sorted(maps.Keys(m.Modules)) {
		mod := m.Modules[name]
		if mod.Layer == "testkit" {
			continue
		}
		for _, dep := range mod.Deps {
			// Whether a module with feature plugin code is used depends on
			// the plugins selected for the build.
			if !used[name][dep] && !m.ownsPluginCode(dep) {
				findings = append(findings, finding{rule: depRule, location: "modules.json",
					detail: fmt.Sprintf("module %s declares dependency %s but does not use it; remove it", name, dep)})
			}
		}
	}
	return findings
}

func (m manifest) ownsPluginCode(mod string) bool {
	return slices.ContainsFunc(m.Modules[mod].Paths, func(p string) bool { return strings.HasPrefix(p, "plugins/") })
}

// cycles reports dependency cycles among modules of the same domain or app layer.
func (m manifest) cycles() []finding {
	var findings []finding
	for _, layer := range []string{"domain", "app"} {
		findings = append(findings, m.layerCycles(layer)...)
	}
	return findings
}
