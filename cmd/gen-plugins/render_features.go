package main

import (
	"fmt"
	"go/format"
	"go/types"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Both roots receive the same direct calls. Each assembly has its own locals.
func renderGo(packageName string, plan *featurePlan) ([]byte, error) {
	var src strings.Builder
	fmt.Fprintf(&src, "%spackage %s\nimport (\n", generated, packageName)
	var body, serviceImports strings.Builder
	if packageName != pluginTestPackage {
		plan.renderRuntime(&body)
	} else {
		plan = plan.testAssembly(&body)
		body.WriteString("type services struct {\n")
		plan.serviceOutputs(&serviceImports, &body)
		body.WriteString("}\n")
	}
	fmt.Fprintln(&body, "func loadFeatures(host *registry.Host, boot config.Bootstrap, out services, result runtimePlugins) error {")
	fmt.Fprintln(&body, "return host.Assemble(func() error {")
	if packageName == pluginTestPackage {
		body.WriteString("if err:=result.inputs.validate();err!=nil{return err}\n")
	}
	for _, p := range plan.order {
		if e := plan.selected[p.Name]; e != nil {
			e.render(&body, p)
		}
	}
	if packageName != pluginTestPackage {
		plan.renderAdapters(&body)
	} else if loop := plan.runtime["agent-loop"]; loop != nil && loop.connect != nil {
		// Tests exercise the same optional bindings without importing the
		// running service (which would create cycles in its own tests).
		fmt.Fprintf(&body, "result.bind(Bindings{%s})\n", loop.connect.argumentsFor("Bindings"))
	}
	fmt.Fprintln(&body, "return nil\n})\n}")
	if strings.Contains(body.String(), "fmt.Errorf(") {
		fmt.Fprintln(&src, `"fmt"`)
		fmt.Fprintln(&src)
	}
	src.WriteString(serviceImports.String())
	fmt.Fprintln(&src, `"github.com/cocofhu/grasp/kernel/registry"
 "github.com/cocofhu/grasp/cmd/grasp/config"`)

	for _, p := range plan.order {
		if e := plan.services[p.Name]; e != nil && e.connect != nil && packageName != pluginTestPackage {
			fmt.Fprintf(&src, "%s %q\n", e.alias, e.path)
		}
		if e := plan.runtime[p.Name]; e != nil && packageName != pluginTestPackage {
			fmt.Fprintf(&src, "%s %q\n", e.alias, e.path)
		}
		if e := plan.selected[p.Name]; e != nil {
			fmt.Fprintf(&src, "%s %q\n", e.alias, e.path)
			for _, part := range e.parts {
				fmt.Fprintf(&src, "%s %q\n", part.alias, part.path)
			}
		}
	}
	fmt.Fprintln(&src, ")")
	src.WriteString(body.String())
	if packageName == pluginTestPackage {
		src.WriteString("\nvar selectedPlugins = map[string]bool{\n")
		for _, p := range plan.order {
			fmt.Fprintf(&src, "%q:true,\n", p.Name)
			for _, part := range p.Parts {
				fmt.Fprintf(&src, "%q:true,\n", p.Name+"/"+part)
			}
		}
		src.WriteString("}\n")
	}
	return format.Source([]byte(src.String()))
}

// The receiving field supplies the slice type, even for private element
// interfaces. Build a fresh slice for each consumer without new imports.
func (f field) value(empty string) string {
	if f.group == "" {
		return f.expr
	}
	if len(f.items) == 0 {
		return "nil"
	}
	return appendValues(empty, f.items)
}

func appendValues(initial string, items providers) string {
	if len(items) == 0 {
		return initial
	}
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = item.expr
	}
	return "append(" + initial + ", " + strings.Join(values, ", ") + ")"
}

func (e *entry) arguments() string {
	return e.argumentsFor(e.alias + ".Inputs")
}

func (e *entry) argumentsFor(typ string) string {
	var args strings.Builder
	for _, in := range e.inputs {
		if !in.parts {
			fmt.Fprintf(&args, "%s:%s,\n", in.name, in.value(typ+"{}."+in.name))
		}
	}
	if args.Len() == 0 {
		return ""
	}
	return "\n" + args.String()
}

func (e *entry) render(src *strings.Builder, p buildmanifest.Plugin) {
	alias := e.alias
	fmt.Fprintf(src, "%sIn := %s.Inputs{%s}\n", alias, alias, e.arguments())
	for _, in := range e.inputs {
		if !in.parts {
			continue
		}
		for i, part := range e.parts {
			fmt.Fprintf(src, "%sItems,err := %s.Install(%s.Inputs{%s})\n", part.alias, part.alias, part.alias, part.arguments())
			fmt.Fprintf(src, "if err!=nil{return fmt.Errorf(%q,err)}\n", "install "+p.Name+"/"+p.Parts[i]+": %w")
			fmt.Fprintf(src, "%sIn.%s=append(%sIn.%s,%sItems...)\n", alias, in.name, alias, in.name, part.alias)
		}
	}
	fmt.Fprintf(src, "%sOut,err:=registry.Register(host,%q,%sIn,%s.Register)\n", alias, p.Name, alias, alias)
	fmt.Fprintln(src, "if err!=nil{return err}")
	if !e.renderChecks(src, p.Name, alias+"Out", "") {
		fmt.Fprintf(src, "_ = %sOut\n", alias)
	}
}

// Check published capabilities before calling any consumer.
func (e *entry) renderChecks(src *strings.Builder, name, result, prefix string) bool {
	checked := false
	for _, out := range e.outputs {
		if nullable(out.typ) {
			test := result + "." + out.name + "==nil"
			if _, ok := out.typ.Underlying().(*types.Interface); ok {
				test = "registry.IsNil(" + result + "." + out.name + ")"
			}
			fmt.Fprintf(src, "if %s{return %sfmt.Errorf(%q)}\n", test, prefix, name+".Outputs."+out.name+" is nil")
			checked = true
		}
	}
	return checked
}
