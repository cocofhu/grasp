package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Each adapter names only the handler methods it consumes. Signature changes
// fail during compilation of every profile selecting that adapter.
func renderRoutes(plugins []buildmanifest.Plugin) ([]byte, error) {
	var source, mounts strings.Builder
	fmt.Fprintf(&source, "%spackage router\nimport (\n%q\n%q\n", generated, "github.com/cocofhu/grasp/plugins/http/mount", "github.com/cocofhu/grasp/plugins/http/handlers")
	for _, p := range plugins {
		if !p.Mount {
			continue
		}
		alias := "routes_" + strings.ReplaceAll(p.Name, "-", "_")
		fmt.Fprintf(&source, "%s %q\n", alias, "github.com/cocofhu/grasp/plugins/"+p.Name+"/routes")
		fmt.Fprintf(&mounts, "%s.Mount(groups,h)\n", alias)
	}
	fmt.Fprintf(&source, ")\nfunc mountRoutes(groups mount.Groups,h *handlers.Handlers){\n%s}\n", mounts.String())
	return format.Source([]byte(source.String()))
}
