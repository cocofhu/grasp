package main

import (
	"fmt"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Adapter inputs are resolved after all constructors, including the owner's.
// These bindings never add a construction edge back to a late provider.
type adapter struct {
	entry
	host bool
}

func readAdapter(pkg *packages.Package, name string, prefix int, contracts packageTypes) (*adapter, error) {
	fn, ok := pkg.Types.Scope().Lookup(name).(*types.Func)
	if !ok {
		return nil, fmt.Errorf("%s: missing %s", pkg.PkgPath, name)
	}
	sig := fn.Signature()
	count := sig.Params().Len() - prefix
	if sig.Results().Len() != 1-prefix || sig.Variadic() || sig.TypeParams().Len() > 0 || count < 1 || count > 2 {
		return nil, fmt.Errorf("%s: invalid %s signature", pkg.PkgPath, name)
	}
	in, ok := pkg.Types.Scope().Lookup("Inputs").(*types.TypeName)
	if !ok {
		if count != 1 {
			return nil, fmt.Errorf("%s: %s requires Inputs", pkg.PkgPath, name)
		}
		return nil, contracts.validate(pkg.PkgPath, name, sig, true)
	}
	if !types.Identical(sig.Params().At(sig.Params().Len()-1).Type(), in.Type()) {
		return nil, fmt.Errorf("%s: last %s argument must be Inputs", pkg.PkgPath, name)
	}
	if err := contracts.validate(pkg.PkgPath, name, sig, count == 2); err != nil {
		return nil, err
	}
	fields, err := readFields(pkg, "Inputs")
	if err != nil {
		return nil, err
	}
	return &adapter{entry: entry{inputs: fields}, host: count == 2}, nil
}

func (plan *featurePlan) addAdapters(p buildmanifest.Plugin, pkgs map[string]*packages.Package, contracts packageTypes) error {
	base := "plugins/" + p.Name + "/"
	if p.Mount {
		if pkgs["plugins/http"] == nil {
			return fmt.Errorf("%s adapter needs http", p.Name)
		}
		a, err := readAdapter(pkgs[base+"routes"], "Mount", 1, contracts)
		if err != nil {
			return err
		}
		plan.routes[p.Name] = a
	}
	if len(p.Tools) != 0 {
		if pkgs["plugins/mcp"] == nil {
			return fmt.Errorf("%s adapter needs mcp", p.Name)
		}
		a, err := readAdapter(pkgs[base+"tools"], "Bind", 0, contracts)
		if err != nil {
			return err
		}
		plan.tools[p.Name] = a
	}
	return nil
}

// Even a legacy Bind without Inputs imports its provider as tools<Name>.
// Numeric segments can collapse distinct plugin names into the same alias.
func (plan *featurePlan) checkToolAliases() error {
	owners := map[string]string{}
	for _, p := range plan.order {
		if len(p.Tools) == 0 {
			continue
		}
		alias := "tools" + serviceName(p.Name)
		if previous, ok := owners[alias]; ok {
			return fmt.Errorf("plugins %s and %s generate the same MCP import alias %s", previous, p.Name, alias)
		}
		owners[alias] = p.Name
	}
	return nil
}

func (plan *featurePlan) bindAdapters(b *bindings) error {
	if err := plan.checkToolAliases(); err != nil {
		return err
	}
	names := map[string]string{}
	for _, p := range plan.order {
		for _, e := range []*entry{plan.services[p.Name], plan.runtime[p.Name], plan.selected[p.Name]} {
			if e != nil && e.connect != nil {
				if err := b.connect(p.Name, e.connect, b.late, nil, false); err != nil {
					return err
				}
			}
		}
		for _, candidate := range []struct {
			transport string
			adapter   *adapter
		}{{"http", plan.routes[p.Name]}, {"mcp", plan.tools[p.Name]}} {
			transport, a := candidate.transport, candidate.adapter
			if a == nil {
				continue
			}
			if plan.runtime[transport] == nil {
				return fmt.Errorf("%s adapter needs %s", p.Name, transport)
			}
			name := serviceName(p.Name)
			if previous := names[name]; previous != "" && previous != p.Name {
				return fmt.Errorf("plugins %s and %s generate the same adapter field %s", previous, p.Name, name)
			}
			names[name] = p.Name
			if err := b.connect(p.Name, &a.entry, b.late, nil, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// The generated transport is the only package importing a plugin's adapter.
// The main package only assigns fields on the inferred, typed input structs.
func (a *adapter) args(fields *strings.Builder, owner, alias, host string) string {
	if a == nil {
		return host
	}
	name := serviceName(owner)
	fmt.Fprintf(fields, "%s %s.Inputs\n", name, alias)
	if a.host {
		return host + ",inputs." + name
	}
	return "inputs." + name
}

func (plan *featurePlan) renderAdapters(body *strings.Builder) {
	var routes, tools strings.Builder
	for _, p := range plan.order {
		plan.services[p.Name].renderConnect(body, p.Name, "out."+serviceName(p.Name))
		plan.runtime[p.Name].renderConnect(body, p.Name, "result."+serviceName(p.Name))
		if e := plan.selected[p.Name]; e != nil {
			e.renderConnect(body, p.Name, e.alias+"Out")
		}
		if a := plan.routes[p.Name]; a != nil {
			a.assign(&routes, "routes", p.Name)
		}
		if a := plan.tools[p.Name]; a != nil {
			a.assign(&tools, "tools", p.Name)
		}
	}
	if plan.runtime["mcp"] != nil {
		body.WriteString("tools:=result.Mcp.Host.ToolInputs()\n")
		body.WriteString(tools.String())
		body.WriteString("if err:=result.Mcp.Host.InstallTools(tools);err!=nil{return err}\n")
	}
	if routes.Len() > 0 {
		body.WriteString("routes:=result.Http.Routes\n")
		body.WriteString(routes.String())
	}
}

func (a *adapter) assign(body *strings.Builder, variable, owner string) {
	for _, in := range a.inputs {
		target := variable + "." + serviceName(owner) + "." + in.name
		fmt.Fprintf(body, "%s=%s\n", target, in.value(target+"[:0:0]"))
	}
}
