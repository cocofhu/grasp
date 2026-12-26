package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Each adapter names only the handler methods it consumes. Signature changes
// fail during compilation of every profile selecting that adapter.
func renderRoutes(plugins []buildmanifest.Plugin, adapters map[string]*adapter) ([]byte, error) {
	var source, mounts, fields strings.Builder
	fmt.Fprintf(&source, "%spackage router\nimport (\n%q\n%q\n", generated, "github.com/cocofhu/grasp/plugins/http/mount", "github.com/cocofhu/grasp/plugins/http/handlers")
	for _, p := range plugins {
		if !p.Mount {
			continue
		}
		alias := "routes_" + strings.ReplaceAll(p.Name, "-", "_")
		fmt.Fprintf(&source, "%s %q\n", alias, "github.com/cocofhu/grasp/plugins/"+p.Name+"/routes")
		group := fmt.Sprintf("groups(%q)", p.Name)
		if len(p.Parts) > 0 {
			group += ".WithParts(" + strings.Join(quoted(p.Parts), ",") + ")"
		}
		fmt.Fprintf(&mounts, "%s.Mount(%s,%s)\n", alias, group, adapters[p.Name].args(&fields, p.Name, alias, "h"))
	}
	fmt.Fprintf(&source, ")\nconst embedEnabled = %t\ntype RouteInputs struct{\n%s}\nfunc mountRoutes(groups func(string) mount.Groups,h *handlers.Handlers,inputs RouteInputs){\n%s}\n", buildmanifest.EmbedEnabled(plugins), fields.String(), mounts.String())
	return format.Source([]byte(source.String()))
}
