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
func renderServices(plugins []buildmanifest.Plugin) ([]byte, error) {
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
		args := []string{"ctx", "cfg"}
		if p.Inputs {
			args = append(args, "in."+field)
		}
		for _, req := range slices.Concat(p.Requires, p.Optional) {
			owner, ok := provided[req]
			if !ok && slices.Contains(p.Optional, req) && !slices.ContainsFunc(plugins, func(decl buildmanifest.Plugin) bool { return slices.Contains(decl.Exports, req) }) {
				args = append(args, "nil")
				continue
			}
			if !ok {
				return nil, fmt.Errorf("%s requires constructible service %q", p.Name, req)
			}
			args = append(args, "out."+owner)
		}
		fmt.Fprintf(&steps, "lifecycle.Step{Name:%q,Start:func(ctx context.Context)(lifecycle.Stop,error){\n", p.Name)
		fmt.Fprintf(&steps, "instance,err:=%s.New(%s)\n", id, strings.Join(args, ","))
		steps.WriteString("if instance==nil {if err==nil{err=errors.New(\"constructor returned no service\")};return nil,err}\n")
		release := "nil"
		if p.OwnsResources {
			release = "instance.Close"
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
