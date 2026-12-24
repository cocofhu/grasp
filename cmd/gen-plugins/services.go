package main

import (
	"fmt"
	"go/format"
	"strings"
)

// Service output types are shared by the production and test roots.
// Both must see every field declared by a selected service, including
// capabilities first consumed by a newly selected extension.
func (plan *featurePlan) serviceOutputs(imports, fields *strings.Builder) {
	for _, p := range plan.order {
		if e := plan.services[p.Name]; e != nil {
			fmt.Fprintf(imports, "%s %q\n", e.alias, e.path)
			fmt.Fprintf(fields, "%s %s.Outputs\n", serviceName(p.Name), e.alias)
		}
	}
}

// The installation phase also runs for initialization without a server.
// Each step owns its cleanup before the next plugin can see its outputs.
func renderServices(plan *featurePlan) ([]byte, error) {
	var imports, options, fields, steps strings.Builder
	plan.serviceOutputs(&imports, &fields)
	var checks bool
	for _, p := range plan.order {
		e := plan.services[p.Name]
		if e == nil {
			continue
		}
		name := serviceName(p.Name)
		if p.Inputs {
			fmt.Fprintf(&options, "%s %s.Options\n", name, e.alias)
		}
		fmt.Fprintf(&steps, "lifecycle.Step{Name:%q,Start:func(ctx context.Context)(lifecycle.Stop,error){\n", p.Name)
		fmt.Fprintf(&steps, "value,stop,err:=registry.Open(ctx,cfg.DecodePlugin,%q,%t,%s.Inputs{%s},%s.Register)\n", p.Name, p.OwnsResources, e.alias, e.arguments(), e.alias)
		steps.WriteString("if err!=nil{return stop,err}\n")
		if e.renderChecks(&steps, p.Name, "value", "stop,") {
			checks = true
		}
		fmt.Fprintf(&steps, "out.%s=value\nreturn stop,nil\n}},\n", name)
	}
	var src strings.Builder
	fmt.Fprintf(&src, "%spackage main\nimport (\n%q\n", generated, "context")
	if checks {
		src.WriteString("\"fmt\"\n")
	}
	src.WriteString(`
 "github.com/cocofhu/grasp/cmd/grasp/config"
 "github.com/cocofhu/grasp/kernel/lifecycle"
 `)
	if steps.Len() > 0 {
		src.WriteString("\"github.com/cocofhu/grasp/kernel/registry\"\n")
	}
	fmt.Fprintf(&src, "%s)\ntype serviceInputs struct{\n%s}\ntype services struct{\n%s}\n", imports.String(), options.String(), fields.String())
	src.WriteString(`func openServices(ctx context.Context,cfg *config.Config,in serviceInputs)(services,lifecycle.Stop,error){
 var out services
 boot:=config.NewBootstrap(ctx,cfg)
 closeAll,err:=lifecycle.Start(boot.Context,
 `)
	fmt.Fprintf(&src, "%s)\nif err!=nil{return services{},nil,err}\nreturn out,closeAll,nil\n}\n", steps.String())
	return format.Source([]byte(src.String()))
}

func serviceName(id string) string {
	var name strings.Builder
	for part := range strings.SplitSeq(id, "-") {
		name.WriteString(strings.ToUpper(part[:1]))
		name.WriteString(part[1:])
	}
	return name.String()
}

// Server plugins consume ready installation services before project features.
// Only the production composition root imports these packages.
func (plan *featurePlan) renderRuntime(src *strings.Builder) {
	src.WriteString("type runtimePlugins struct{\n")
	for _, p := range plan.order {
		if e := plan.runtime[p.Name]; e != nil {
			fmt.Fprintf(src, "%s %s.Outputs\n", serviceName(p.Name), e.alias)
		}
	}
	src.WriteString("}\n")
	if len(plan.runtime) == 0 {
		return
	}
	src.WriteString(`func loadRuntime(host *registry.Host, boot config.Bootstrap, out services)(runtimePlugins,error){
 var result runtimePlugins
 err := host.Assemble(func()error{
 var err error
 `)
	for _, p := range plan.order {
		e := plan.runtime[p.Name]
		if e == nil {
			continue
		}
		dst := "result." + serviceName(p.Name)
		fmt.Fprintf(src, "%s,err=registry.Register(host,%q,%s.Inputs{%s},%s.Register)\n", dst, p.Name, e.alias, e.arguments(), e.alias)
		src.WriteString("if err!=nil{return err}\n")
		e.renderChecks(src, p.Name, dst, "")
	}
	src.WriteString("return nil\n})\nif err!=nil{return runtimePlugins{},err}\nreturn result,nil\n}\n")
}
