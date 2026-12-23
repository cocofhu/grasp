package main

import (
	"fmt"
	"go/format"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Each dependency is a direct argument checked by the Go compiler. The
// assembly holds references only to implementations in this product.
func renderServices(plan *featurePlan) ([]byte, error) {
	plugins := plan.order
	var imports, options, fields, steps strings.Builder
	provided := map[string]string{}
	for _, p := range plugins {
		if !p.Service {
			continue
		}
		id := "plugin" + serviceName(p.Name)
		field := serviceName(p.Name)
		fmt.Fprintf(&imports, "%s %q\n", id, "github.com/cocofhu/grasp/plugins/"+p.Name)
		if p.Inputs {
			fmt.Fprintf(&options, "%s %s.Options\n", field, id)
		}
		fmt.Fprintf(&fields, "%s *%s.Service\n", field, id)
		contract := plan.services[p.Name]
		args, err := plan.serviceArgs(p, provided)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&steps, "lifecycle.Step{Name:%q,Start:func(ctx context.Context)(lifecycle.Stop,error){\n", p.Name)
		fmt.Fprintf(&steps, "instance,err:=%s.New(%s)\n", id, strings.Join(args, ","))
		steps.WriteString("if instance==nil {if err==nil{err=errors.New(\"constructor returned no service\")};return nil,err}\n")
		release := "nil"
		if p.OwnsResources {
			release = "instance.Close"
		}
		if contract != nil && len(contract.outputs) > 0 {
			fmt.Fprintf(&fields, "%sOutputs %s.Outputs\n", field, id)
			steps.WriteString("if err==nil {\n")
			fmt.Fprintf(&steps, "out.%sOutputs=instance.Outputs()\n", field)
			for _, out := range contract.outputs {
				if nullable(out.typ) {
					fmt.Fprintf(&steps, "if out.%sOutputs.%s==nil{return %s,errors.New(%q)}\n", field, out.name, release, p.Name+".Outputs."+out.name+" is nil")
				}
			}
			steps.WriteString("}\n")
		}
		fmt.Fprintf(&steps, "out.%s=instance\nreturn %s,err\n}},\n", field, release)
		for _, name := range p.Exports {
			provided[name] = field
		}
	}
	var source strings.Builder
	fmt.Fprintf(&source, "%spackage main\nimport (\n%q\n", generated, "context")
	if steps.Len() > 0 {
		source.WriteString("\"errors\"\n")
	}
	source.WriteString("\n\"github.com/cocofhu/grasp/internal/config\"\n\"github.com/cocofhu/grasp/kernel/lifecycle\"\n")
	fmt.Fprintf(&source, "%s)\ntype serviceInputs struct{\n%s}\ntype services struct{\n%s}\n", imports.String(), options.String(), fields.String())
	source.WriteString("func openServices(ctx context.Context,cfg *config.Config,in serviceInputs)(services,lifecycle.Stop,error){\nvar out services\n")
	fmt.Fprintf(&source, "closeAll,err:=lifecycle.Start(ctx,\n%s)\nif err!=nil{return services{},nil,err}\nreturn out,closeAll,nil\n}\n", steps.String())
	return format.Source([]byte(source.String()))
}

func serviceName(id string) string {
	var name strings.Builder
	for part := range strings.SplitSeq(id, "-") {
		name.WriteString(strings.ToUpper(part[:1]))
		name.WriteString(part[1:])
	}
	return name.String()
}

// Existing manifest arguments precede the opt-in typed Inputs value.
func (plan *featurePlan) serviceArgs(p buildmanifest.Plugin, provided map[string]string) ([]string, error) {
	field := serviceName(p.Name)
	id := "plugin" + field
	args := []string{"ctx", "cfg"}
	if p.Inputs {
		args = append(args, "in."+field)
	}
	for _, req := range slices.Concat(p.Requires, p.Optional) {
		owner, ok := provided[req]
		if !ok && slices.Contains(p.Optional, req) && !slices.ContainsFunc(plan.order, func(decl buildmanifest.Plugin) bool { return slices.Contains(decl.Exports, req) }) {
			args = append(args, "nil")
			continue
		}
		if !ok {
			return nil, fmt.Errorf("%s requires constructible service %q", p.Name, req)
		}
		args = append(args, "out."+owner)
	}
	contract := plan.services[p.Name]
	if contract != nil && contract.hasInputs {
		args = append(args, id+".Inputs{"+contract.arguments()+"}")
	}
	return args, nil
}
