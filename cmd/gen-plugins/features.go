package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const (
	modulePath        = "github.com/cocofhu/grasp/"
	hostConfigPath    = "cmd/grasp/config"
	enabledTag        = "true"
	pluginTestPackage = "plugintest"
)

// One Load gives all contracts the same Go type identity, including aliases.
// Neither generated composition root is needed to bootstrap this pass.
func loadContracts(root string, plugins []buildmanifest.Plugin, contracts packageTypes) (map[string]*packages.Package, error) {
	paths := []string{hostConfigPath, "kernel/registry"}
	for _, p := range plugins {
		if p.Mount {
			paths = append(paths, "plugins/"+p.Name+"/routes")
		}
		if len(p.Tools) > 0 {
			paths = append(paths, "plugins/"+p.Name+"/tools")
		}
		if !p.Server {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "plugins", p.Name, "plugin.go")); err != nil {
			return nil, err
		}
		paths = append(paths, "plugins/"+p.Name)
		for _, part := range p.Parts {
			paths = append(paths, "plugins/"+p.Name+"/parts/"+part)
		}
	}
	patterns := make([]string, len(paths))
	for i, p := range paths {
		patterns[i] = "./" + p
	}
	pkgs, err := packages.Load(&packages.Config{Dir: root, Mode: packages.NeedName | packages.NeedTypes | packages.NeedSyntax | packages.NeedFiles | packages.NeedCompiledGoFiles}, patterns...)
	if err != nil {
		return nil, err
	}
	loaded := make(map[string]*packages.Package)
	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			return nil, fmt.Errorf("%s: %s", pkg.PkgPath, pkg.Errors[0])
		}
		if strings.HasPrefix(pkg.PkgPath, modulePath+"plugins/") {
			if err := checkConfigImports(pkg.Types, contracts); err != nil {
				return nil, err
			}
		}
		loaded[strings.TrimPrefix(pkg.PkgPath, modulePath)] = pkg
	}
	for _, p := range paths {
		if loaded[p] == nil {
			return nil, fmt.Errorf("missing package %s", p)
		}
	}
	return loaded, nil
}

// An imported host package could expose the full snapshot outside the
// plugin's bootstrap scope, even through a helper or a blank import.
func checkConfigImports(pkg *types.Package, visited packageTypes) error {
	if visited[pkg.Path()] != nil {
		return nil
	}
	visited[pkg.Path()] = pkg
	for _, dep := range pkg.Imports() {
		if dep.Path() == modulePath+hostConfigPath {
			return fmt.Errorf("%s cannot import %s (declare plugin settings in Inputs)", pkg.Path(), hostConfigPath)
		}
		if strings.HasPrefix(dep.Path(), modulePath) {
			if err := checkConfigImports(dep, visited); err != nil {
				return err
			}
		}
	}
	return nil
}

type field struct {
	name, path, capability, recipient string
	typ                               types.Type
	optional, parts                   bool
	group                             string
	items                             providers
	// Bound expressions refer to a prior result or an explicitly optional nil.
	expr, bindingOwner string
}

type entry struct {
	path, alias     string
	inputs, outputs []field
	parts           []*entry
	connect         *entry
	options         []field
}

type featurePlan struct {
	routes, tools map[string]*adapter
	bootstrap     []field
	runtime       map[string]*entry
	selected      map[string]*entry
	services      map[string]*entry
	order         []buildmanifest.Plugin
}

func readFields(pkg *packages.Package, name string) ([]field, error) {
	obj := pkg.Types.Scope().Lookup(name)
	if obj == nil {
		return nil, fmt.Errorf("%s: missing %s", pkg.PkgPath, name)
	}
	fields, ok := obj.Type().Underlying().(*types.Struct)
	if named, ok := types.Unalias(obj.Type()).(*types.Named); ok && named.TypeParams().Len() > 0 && named.TypeArgs().Len() == 0 {
		return nil, fmt.Errorf("%s.%s cannot have unbound type parameters", pkg.PkgPath, name)
	}
	if _, typeName := obj.(*types.TypeName); !ok || !typeName {
		return nil, fmt.Errorf("%s.%s must be a struct", pkg.PkgPath, name)
	}
	var result []field
	for i := 0; i < fields.NumFields(); i++ {
		f := fields.Field(i)
		tag := reflect.StructTag(fields.Tag(i))
		pos := pkg.Fset.Position(f.Pos())
		path := fmt.Sprintf("%s.%s.%s (%s:%d)", strings.TrimPrefix(pkg.PkgPath, modulePath), name, f.Name(), filepath.Base(pos.Filename), pos.Line)
		if !f.Exported() || f.Embedded() {
			return nil, fmt.Errorf("%s: expected exported, explicit field", path)
		}
		value := field{name: f.Name(), path: path, typ: f.Type()}
		if err := value.readTags(tag, name); err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, nil
}

func (f *field) readTags(tag reflect.StructTag, name string) error {
	capName, named := tag.Lookup("cap")
	if named && (capName == "" || strings.TrimSpace(capName) != capName) {
		return fmt.Errorf("%s: invalid capability name", f.path)
	}
	recipient, scoped := tag.Lookup("plugin")
	if scoped && (name != "Bootstrap" || recipient == "" || strings.TrimSpace(recipient) != recipient) {
		return fmt.Errorf("%s: invalid bootstrap recipient", f.path)
	}
	optional, opt := tag.Lookup("optional")
	parts, hasParts := tag.Lookup("parts")
	if group, ok := tag.Lookup("group"); ok {
		if named || scoped || opt || hasParts || group == "" || strings.TrimSpace(group) != group || name == "Bootstrap" {
			return fmt.Errorf("%s: invalid group tag, use a non-empty name without cap, plugin, parts or optional", f.path)
		}
		if _, ok := f.typ.Underlying().(*types.Slice); name != "Outputs" && !ok {
			return fmt.Errorf("%s: group %q requires a slice input", f.path, group)
		}
		f.group = group
		return nil
	}
	if opt && ((name != "Inputs" && name != "Bindings") || optional != enabledTag || !optionalType(f.typ)) {
		return fmt.Errorf("%s: optional input must be an interface or pointer", f.path)
	}
	if hasParts && (name != "Inputs" || parts != enabledTag || opt || named) {
		return fmt.Errorf("%s: invalid parts field", f.path)
	}
	f.capability, f.recipient, f.optional, f.parts = capName, recipient, opt, hasParts
	return nil
}

func optionalType(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Interface, *types.Pointer:
		return true
	}
	return false
}

// Functions can also be published as domain operations.
func nullable(t types.Type) bool {
	_, fn := t.Underlying().(*types.Signature)
	return fn || optionalType(t)
}

// Validate the top-level declaration in plugin.go, never method names or bodies.
func readEntry(pkg *packages.Package, alias string, env, partType types.Type) (*entry, error) {
	e := &entry{path: pkg.PkgPath, alias: alias}
	var err error
	e.inputs, err = readFields(pkg, "Inputs")
	if err != nil {
		return nil, err
	}
	params := []types.Type{pkg.Types.Scope().Lookup("Inputs").Type()}
	result := partType
	name := "Install"
	if partType == nil {
		name = "Register"
		if !hasRegister(pkg) {
			return nil, fmt.Errorf("%s/plugin.go: missing top-level Register", pkg.PkgPath)
		}
		e.outputs, err = readFields(pkg, "Outputs")
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"Inputs", "Outputs"} {
			obj := pkg.Types.Scope().Lookup(name)
			if filepath.Base(pkg.Fset.Position(obj.Pos()).Filename) != "plugin.go" {
				return nil, fmt.Errorf("%s/plugin.go: declare %s here", pkg.PkgPath, name)
			}
		}
		params = append([]types.Type{env}, params...)
		result = pkg.Types.Scope().Lookup("Outputs").Type()
	}
	fn, ok := pkg.Types.Scope().Lookup(name).(*types.Func)
	if !ok {
		return nil, fmt.Errorf("%s: missing %s", pkg.PkgPath, name)
	}
	sig := fn.Signature()
	if sig.Variadic() || sig.TypeParams().Len() != 0 || sig.Params().Len() != len(params) || sig.Results().Len() != 2 ||
		!types.Identical(sig.Results().At(0).Type(), result) || !types.Identical(sig.Results().At(1).Type(), types.Universe.Lookup("error").Type()) {
		return nil, fmt.Errorf("%s: invalid %s signature, expected %d parameters and (%s, error)", pkg.PkgPath, name, len(params), result)
	}
	for i, t := range params {
		if !types.Identical(sig.Params().At(i).Type(), t) {
			return nil, fmt.Errorf("%s.%s argument %d must be %s", pkg.PkgPath, name, i+1, t)
		}
	}
	return e, nil
}

func hasRegister(pkg *packages.Package) bool {
	for _, file := range pkg.Syntax {
		if filepath.Base(pkg.Fset.Position(file.Pos()).Filename) != "plugin.go" {
			continue
		}
		for _, decl := range file.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == "Register" {
				return true
			}
		}
	}
	return false
}

func planFeatures(root string, plugins []buildmanifest.Plugin) (*featurePlan, error) {
	plan := &featurePlan{
		routes: make(map[string]*adapter), tools: make(map[string]*adapter),
		runtime: make(map[string]*entry), selected: make(map[string]*entry),
		services: make(map[string]*entry), order: plugins,
	}
	contracts := make(packageTypes)
	pkgs, err := loadContracts(root, plugins, contracts)
	if err != nil {
		return nil, err
	}
	env := pkgs["kernel/registry"].Types.Scope().Lookup("Env")
	if env == nil {
		return nil, fmt.Errorf("kernel/registry: missing Env")
	}
	plan.bootstrap, err = readFields(pkgs[hostConfigPath], "Bootstrap")
	if err != nil {
		return nil, err
	}
	for _, p := range plugins {
		path := "plugins/" + p.Name
		if err := plan.addAdapters(p, pkgs, contracts); err != nil {
			return nil, err
		}
		if !p.Server {
			continue
		}
		if err := plan.addPlugin(p, pkgs[path], pkgs, env.Type()); err != nil {
			return nil, err
		}
	}
	if err := plan.bind(); err != nil {
		return nil, err
	}
	return plan, nil
}

func (plan *featurePlan) addPlugin(p buildmanifest.Plugin, pkg *packages.Package, pkgs map[string]*packages.Package, env types.Type) error {
	if len(p.Parts) > 0 && !p.Extension {
		return fmt.Errorf("%s: only feature roots accept parts", p.Name)
	}
	if p.Service && p.Extension {
		return fmt.Errorf("%s: choose one registration phase", p.Name)
	}
	alias := "plugin" + serviceName(p.Name)
	if p.Extension {
		alias = "feature_" + strings.ReplaceAll(p.Name, "-", "_")
	}
	e, err := readEntry(pkg, alias, env, nil)
	if err != nil {
		return err
	}
	if err := e.readConnect(pkg); err != nil {
		return err
	}
	switch {
	case p.Service:
		if p.Inputs {
			options, ok := pkg.Types.Scope().Lookup("Options").(*types.TypeName)
			if !ok {
				return fmt.Errorf("%s: inputs requires Options", pkg.PkgPath)
			}
			e.options = []field{{name: serviceName(p.Name), path: "serviceInputs." + serviceName(p.Name), typ: options.Type()}}
		}
		plan.services[p.Name] = e
	case p.Extension:
		if err := e.readParts(p, pkgs, env); err != nil {
			return err
		}
		plan.selected[p.Name] = e
	default:
		plan.runtime[p.Name] = e
	}
	return nil
}

func (e *entry) readParts(p buildmanifest.Plugin, pkgs map[string]*packages.Package, env types.Type) error {
	path := "plugins/" + p.Name
	var list types.Type
	for _, in := range e.inputs {
		if !in.parts {
			continue
		}
		if _, ok := in.typ.Underlying().(*types.Slice); !ok || list != nil {
			return fmt.Errorf("%s: expected a single parts slice", in.path)
		}
		list = in.typ
	}
	if len(p.Parts) > 0 && list == nil {
		return fmt.Errorf("%s.Inputs must declare a parts slice", p.Name)
	}
	for i, part := range p.Parts {
		pkg := pkgs[path+"/parts/"+part]
		info, err := readEntry(pkg, fmt.Sprintf("part_%s_%d_%s", strings.ReplaceAll(p.Name, "-", "_"), i, strings.ReplaceAll(part, "-", "_")), env, list)
		if err != nil {
			return err
		}
		e.parts = append(e.parts, info)
	}
	return nil
}
