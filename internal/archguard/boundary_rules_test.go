package archguard

import (
	"fmt"
	"go/types"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/plugintest"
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
	if !strings.HasSuffix(typeID(fn.Signature().Recv().Type()), "/database.Handle") ||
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
			if !used[name][dep] && !m.omittedProvider(dep) {
				findings = append(findings, finding{rule: depRule, location: "architecture.json",
					detail: fmt.Sprintf("module %s declares dependency %s but does not use it; remove it", name, dep)})
			}
		}
	}
	return findings
}

// Generated registrations omit only the providers outside the active build.
func (m manifest) omittedProvider(name string) bool {
	dir, ok := strings.CutPrefix(m.Modules[name].Dir, "plugins/")
	plugin, _, _ := strings.Cut(dir, "/")
	return ok && !plugintest.Selected(plugin)
}

// cycles reports dependency cycles among modules of the same domain or app layer.
func (m manifest) cycles() []finding {
	var findings []finding
	for _, layer := range []string{"domain", "app"} {
		findings = append(findings, m.layerCycles(layer)...)
	}
	return findings
}
