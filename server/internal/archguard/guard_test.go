package archguard

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
	"gorm.io/gorm/schema"

	"github.com/cocofhu/grasp/internal/serverschema"
)

type rule string

const (
	coverageRule rule = "ownership"
	layerRule    rule = "layers"
	depRule      rule = "dependencies"
	cycleRule    rule = "cycles"
	tableRule    rule = "tables"
	lineRule     rule = "package lines"
	apiWidthRule rule = "api width"
	seamRule     rule = "seams"
	pluginRule   rule = "plugin boundaries"
)

const apiWidthBudget = 40

type finding struct {
	rule     rule
	key      string // non-empty only for checks with an allowlist
	location string
	detail   string
	count    int // observed size for a ratcheted package budget
}

func (f finding) String() string {
	if f.key != "" {
		return fmt.Sprintf("%s: %s [%s: %s]", f.location, f.detail, f.rule, f.key)
	}
	return f.location + ": " + f.detail
}

func TestArchitecture(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fsys := os.DirFS(root)
	var m manifest
	if err := readManifest(fsys, &m); err != nil {
		t.Fatal(err)
	}
	if m.Seams == nil {
		t.Fatal("modules.json: declare seams as an object")
	}
	var allowlist map[string]string
	if err := readJSON(fsys, "internal/archguard/allowlist.json", &allowlist); err != nil {
		t.Fatal(err)
	}
	findings := inspect(t, root, m, registeredTables(), "./internal/...", "./cmd/...")
	violations, counts := applyAllowlist(findings, allowlist)
	if report := os.Getenv("ARCHGUARD_REPORT"); report != "" {
		if err := appendReport(report, counts); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range violations {
		t.Error(f)
	}
}

func registeredTables() []tableInfo {
	names := schema.NamingStrategy{}
	var tables []tableInfo
	for _, model := range serverschema.Tables() {
		typ := reflect.TypeOf(model).Elem()
		name := typ.Name()
		if typ.PkgPath() == "github.com/cocofhu/grasp/internal/modelrouting" {
			name = "Model" + name
		}
		sql := names.TableName(typ.Name())
		if named, ok := model.(schema.Tabler); ok {
			sql = named.TableName()
		}
		tables = append(tables, tableInfo{name: name, sql: sql, typeID: typ.PkgPath() + "." + typ.Name()})
	}
	return tables
}

func inspect(t *testing.T, root string, m manifest, tables []tableInfo, patterns ...string) []finding {
	t.Helper()
	fsys, files, pluginPatterns, plugins, err := architectureSources(root)
	if err != nil {
		t.Fatal(err)
	}
	owners, findings := m.resolve(fsys, files, tables)
	mode := packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
		packages.NeedTypes | packages.NeedTypesInfo
	if len(m.Seams) != 0 {
		mode |= packages.NeedModule
	}
	pkgs, err := packages.Load(&packages.Config{Dir: root, Mode: mode}, append(patterns, pluginPatterns...)...)
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) != 0 {
		t.Fatal("cannot type-check packages for archguard")
	}
	findings = append(findings, m.inspectPackages(root, pkgs, owners, tables)...)
	findings = append(findings, m.cycles()...)
	findings = append(findings, packageSizes(files)...)
	findings = append(findings, moduleAPIWidths(root, pkgs)...)
	findings = append(findings, m.inspectSeams(root, pkgs, files, owners)...)
	findings = append(findings, m.inspectPluginImports(root, pkgs, plugins)...)
	findings = append(findings, inspectSessionSandboxBoundary(root, pkgs)...)
	return findings
}

func (m manifest) inspectPackages(root string, pkgs []*packages.Package, owners ownership, tables []tableInfo) []finding {
	byType, bySQL := make(map[string]string), make(map[string]string)
	for _, table := range tables {
		byType[table.typeID] = table.name
		bySQL[table.sql] = table.name
	}
	seen := make(map[string]bool)
	unitDecls := make(map[string]bool)
	var findings []finding
	report := func(f finding) {
		id := string(f.rule) + ":" + f.key + ":" + f.detail
		if !seen[id] {
			seen[id] = true
			findings = append(findings, f)
		}
	}
	// A production import of a testkit package is invalid even if it only
	// imports the package for its side effects.
	testkits := m.testkitPackages(root, pkgs, owners)
	used := make(usedDependencies)
	for _, pkg := range pkgs {
		info := pkg.TypesInfo
		for _, file := range pkg.Syntax {
			filename := within(root, pkg.Fset.Position(file.Package).Filename)
			from := owners.files[filename]
			if from == "" {
				continue
			}
			for _, spec := range file.Imports {
				importPath, _ := strconv.Unquote(spec.Path.Value)
				if to := testkits[importPath]; to != "" {
					report(finding{rule: layerRule, location: filename, detail: fmt.Sprintf(
						"module %s imports testkit module %s in production code; import it only from tests", from, to)})
				}
			}
			for _, declaration := range file.Decls {
				if fn, ok := declaration.(*ast.FuncDecl); ok {
					obj := info.Defs[fn.Name].(*types.Func)
					unitDecls[filename+"#"+declarationName(obj)] = true
				}
			}
			scan := transactionScan{
				root: root, fileSet: pkg.Fset, info: info, from: from, owners: owners, byType: byType, bySQL: bySQL,
			}
			findings = append(findings, m.transactionFindings(filename, file, scan)...)
			findings = append(findings, storageFieldFindings(filename, file, pkg.Fset, info)...)
			m.inspectFileReferences(scan, filename, pkg.PkgPath, file, report, used)
		}
	}
	findings = append(findings, m.unusedDependencies(used)...)
	for _, unit := range m.UnitsOfWork {
		filename, _, _ := strings.Cut(unit, "#")
		if !unitDecls[unit] || m.Modules[owners.files[filename]].Layer != "app" {
			findings = append(findings, finding{rule: coverageRule, location: "modules.json",
				detail: fmt.Sprintf("work unit %q must name an existing app-layer function or method", unit)})
		}
	}
	return findings
}

func (m manifest) testkitPackages(root string, pkgs []*packages.Package, owners ownership) map[string]string {
	testkits := make(map[string]string)
	for _, pkg := range pkgs {
		for _, filename := range pkg.GoFiles {
			name := owners.files[within(root, filename)]
			if m.Modules[name].Layer == "testkit" {
				testkits[pkg.PkgPath] = name
			}
		}
	}
	return testkits
}

func (m manifest) inspectFileReferences(scan transactionScan, filename, pkgPath string, file *ast.File, report func(finding), used usedDependencies) {
	from, root, info, owners := scan.from, scan.root, scan.info, scan.owners
	byType, bySQL := scan.byType, scan.bySQL
	var definitions map[ast.Node]bool
	if m.Modules[from].Layer == "platform" {
		definitions = tableDefinitions(pkgPath, file, info, byType)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		var tableName string
		switch n := node.(type) {
		case *ast.Ident:
			obj := info.Uses[n]
			if !moduleSymbol(obj) {
				return true
			}
			declFile := within(root, scan.fileSet.Position(obj.Pos()).Filename)
			to := owners.files[declFile]
			if to != "" && from != to {
				used.add(from, to)
				for _, f := range m.checkDependency(filename, from, to) {
					report(f)
				}
				for _, f := range m.boundaryFindings(filename, from, to, declFile, obj) {
					report(f)
				}
			}
			if f, ok := connectionFinding(filename, declFile, obj); ok {
				report(f)
			}
			if typeName, ok := obj.(*types.TypeName); ok && !definitions[n] {
				tableName = byType[typeID(typeName.Type())]
			}
		case *ast.CallExpr:
			tableName = bySQL[gormTable(info, n)]
		}
		if tableName != "" && owners.tables[tableName] != "" && owners.tables[tableName] != from {
			report(finding{
				rule: tableRule, key: from + " -> " + tableName, location: filename,
				detail: fmt.Sprintf("module %s uses table %s owned by %s; go through that module's API",
					from, tableName, owners.tables[tableName]),
			})
		}
		return true
	})
}

// Table declarations and the migration inventory belong to the legacy models
// registry. Executable references from their methods still count.
func tableDefinitions(pkg string, file *ast.File, info *types.Info, byType map[string]string) map[ast.Node]bool {
	marked := make(map[ast.Node]bool)
	mark := func(node ast.Node) {
		ast.Inspect(node, func(n ast.Node) bool {
			if n != nil {
				marked[n] = true
			}
			return true
		})
	}
	for _, declaration := range file.Decls {
		switch decl := declaration.(type) {
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if typ, ok := spec.(*ast.TypeSpec); ok && byType[typeID(info.Defs[typ.Name].Type())] != "" {
					mark(typ)
				}
			}
		case *ast.FuncDecl:
			markTableFunction(pkg, decl, info, byType, mark)
		}
	}
	return marked
}

func markTableFunction(pkg string, decl *ast.FuncDecl, info *types.Info, byType map[string]string, mark func(ast.Node)) {
	if decl.Recv != nil {
		receiver := info.TypeOf(decl.Recv.List[0].Type)
		if byType[typeID(receiver)] != "" {
			mark(decl.Recv)
		}
	}
	if pkg == "github.com/cocofhu/grasp/internal/models" && decl.Name.Name == "AllModels" {
		for _, statement := range decl.Body.List {
			if ret, ok := statement.(*ast.ReturnStmt); ok {
				mark(ret)
			}
		}
	}
}

func within(root, filename string) string {
	if filename == "" {
		return ""
	}
	rel, err := filepath.Rel(root, filename)
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(rel)
	if plugin, ok := strings.CutPrefix(rel, "../plugins/"); ok {
		return "plugins/" + plugin
	}
	return rel
}

func moduleSymbol(obj types.Object) bool {
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	if _, ok := obj.(*types.Func); ok {
		return true
	}
	return obj.Parent() == obj.Pkg().Scope()
}

func typeID(typ types.Type) string {
	switch t := types.Unalias(typ).(type) {
	case *types.Named:
		if t.Obj().Pkg() != nil {
			return t.Obj().Pkg().Path() + "." + t.Obj().Name()
		}
	case *types.Pointer:
		return typeID(t.Elem())
	case *types.Slice:
		return typeID(t.Elem())
	case *types.Array:
		return typeID(t.Elem())
	}
	return ""
}

func declarationName(fn *types.Func) string {
	if recv := fn.Signature().Recv(); recv != nil {
		typ := types.Unalias(recv.Type())
		if ptr, ok := typ.(*types.Pointer); ok {
			typ = ptr.Elem()
		}
		return typ.(*types.Named).Obj().Name() + "." + fn.Name()
	}
	return fn.Name()
}

func gormTable(info *types.Info, call *ast.CallExpr) string {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Table" || len(call.Args) == 0 {
		return ""
	}
	fn, ok := info.Uses[selector.Sel].(*types.Func)
	if !ok || fn.Pkg().Path() != "gorm.io/gorm" || fn.Signature().Recv() == nil {
		return ""
	}
	argument := info.Types[call.Args[0]].Value
	if argument == nil || argument.Kind() != constant.String {
		return ""
	}
	return constant.StringVal(argument)
}

func (m manifest) checkDependency(filename, from, to string) []finding {
	source, target := m.Modules[from], m.Modules[to]
	key := from + " -> " + to
	if source.Layer == "testkit" || target.Layer == "testkit" {
		// Testkit imports are checked separately using the import declaration.
		return nil
	}
	var result []finding
	if slices.Index(m.Layers, source.Layer) < slices.Index(m.Layers, target.Layer) {
		result = append(result, finding{rule: layerRule, key: key, location: filename,
			detail: fmt.Sprintf("module %s (%s) uses %s (%s); move the orchestration to the higher layer",
				from, source.Layer, to, target.Layer)})
	}
	if target.Layer != "platform" && !slices.Contains(source.Deps, to) {
		result = append(result, finding{rule: depRule, location: filename,
			detail: fmt.Sprintf("declare dependency %s in modules.json", key)})
	}
	return result
}

func (m manifest) layerCycles(layer string) []finding {
	forward, reverse := make(map[string][]string), make(map[string][]string)
	for name, mod := range m.Modules {
		if mod.Layer != layer {
			continue
		}
		for _, other := range mod.Deps {
			if m.Modules[other].Layer == layer {
				forward[name] = append(forward[name], other)
				reverse[other] = append(reverse[other], name)
			}
		}
	}
	seen := make(map[string]bool)
	var findings []finding
	for _, start := range slices.Sorted(maps.Keys(forward)) {
		if seen[start] {
			continue
		}
		upstream := reachable(reverse, start)
		var members []string
		for member := range reachable(forward, start) {
			if upstream[member] {
				members = append(members, member)
				seen[member] = true
			}
		}
		if len(members) > 1 {
			slices.Sort(members)
			names := strings.Join(members, ", ")
			key := "cycle: " + names
			if layer != "domain" {
				key = layer + " " + key
			}
			findings = append(findings, finding{rule: cycleRule, key: key, location: "modules.json",
				detail: layer + " modules form a cycle; break dependencies among " + names})
		}
	}
	return findings
}

func reachable(edges map[string][]string, start string) map[string]bool {
	seen := make(map[string]bool)
	var visit func(string)
	visit = func(node string) {
		if seen[node] {
			return
		}
		seen[node] = true
		for _, next := range edges[node] {
			visit(next)
		}
	}
	visit(start)
	return seen
}

func packageSizes(files []sourceFile) []finding {
	packages := make(map[string]int)
	for _, file := range files {
		packages[path.Dir(file.path)] += file.lines
	}
	var findings []finding
	for _, name := range slices.Sorted(maps.Keys(packages)) {
		if lines := packages[name]; lines > packageLineBudget {
			findings = append(findings, finding{rule: lineRule, key: name, location: name, count: lines,
				detail: fmt.Sprintf("%d non-test lines exceeds the %d-line budget; put new code in a module package",
					lines, packageLineBudget)})
		}
	}
	return findings
}

func moduleAPIWidths(root string, pkgs []*packages.Package) []finding {
	var findings []finding
	for _, pkg := range pkgs {
		if len(pkg.GoFiles) == 0 {
			continue
		}
		directory := path.Dir(within(root, pkg.GoFiles[0]))
		parts := strings.Split(directory, "/")
		if len(parts) != 3 || parts[0] != "internal" || parts[2] != "api" {
			continue
		}
		count := 0
		for _, name := range pkg.Types.Scope().Names() {
			if ast.IsExported(name) {
				count++
			}
		}
		if count > apiWidthBudget {
			// Keep the import-path cap distinct from the directory-keyed line cap.
			findings = append(findings, finding{
				rule: apiWidthRule, key: pkg.PkgPath, location: directory, count: count,
				detail: fmt.Sprintf("exports %d package-level names, exceeding the %d-name budget; keep module APIs narrow",
					count, apiWidthBudget),
			})
		}
	}
	return findings
}

func applyAllowlist(findings []finding, allowlist map[string]string) ([]finding, map[rule]int) {
	used := make(map[string]bool)
	counts := make(map[rule]int)
	var violations []finding
	for _, f := range findings {
		entry, ok := allowlist[f.key]
		if f.key == "" || !ok {
			violations = append(violations, f)
			continue
		}
		if !used[f.key] {
			counts[f.rule]++
			used[f.key] = true
		}
		reason := entry
		budget, unit := 0, ""
		switch f.rule {
		case lineRule:
			budget, unit = packageLineBudget, "line count"
		case apiWidthRule:
			budget, unit = apiWidthBudget, "name count"
		}
		if budget > 0 {
			limit, rest, ok := strings.Cut(entry, ":")
			cap, err := strconv.Atoi(strings.TrimSpace(limit))
			if !ok || err != nil || cap <= budget {
				f.detail = fmt.Sprintf("write the cap as a %s above the budget, followed by a colon and a reason", unit)
				violations = append(violations, f)
				continue
			}
			if f.count > cap {
				f.detail += fmt.Sprintf("; recorded cap is %d", cap)
				violations = append(violations, f)
			}
			reason = rest
		}
		if strings.TrimSpace(reason) == "" {
			f.detail = "allowlist entry has no reason"
			violations = append(violations, f)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(allowlist)) {
		if !used[key] {
			violations = append(violations, finding{rule: coverageRule, location: "allowlist.json",
				detail: fmt.Sprintf("entry %q matches no finding; remove it", key)})
		}
	}
	return violations, counts
}

func appendReport(filename string, counts map[rule]int) error {
	f, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprint(f, "\n| Archguard check | Allowlist entries |\n| --- | ---: |\n"); err != nil {
		return err
	}
	for _, key := range []rule{layerRule, cycleRule, tableRule, lineRule, apiWidthRule, seamRule, transactionRule, storeFieldRule, apiImportRule, connectionRule} {
		if _, err := fmt.Fprintf(f, "| %s | %d |\n", key, counts[key]); err != nil {
			return err
		}
	}
	return nil
}
