package main

import (
	"fmt"
	"go/format"
	"path"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Schema packages publish the actual GORM models. Storage owns the connection
// and bootstrap protocol, and never imports a business module.
func renderTables(plugins []buildmanifest.Plugin) ([]byte, error) {
	var code, providers strings.Builder
	fmt.Fprintf(&code, "%spackage serverschema\nimport (\n", generated)
	for _, p := range plugins {
		for _, name := range p.Schemas {
			alias := strings.ReplaceAll(path.Base(name), "-", "_") + "schema"
			fmt.Fprintf(&code, "%s %q\n", alias, "github.com/cocofhu/grasp/"+name+"/schema")
			fmt.Fprintf(&providers, "tables=append(tables,%s.Tables()...)\n", alias)
		}
	}
	fmt.Fprintf(&code, ")\nfunc Tables() []any{\nvar tables []any\n%sreturn tables\n}\n", providers.String())
	return format.Source([]byte(code.String()))
}
