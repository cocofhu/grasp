package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Schema packages publish the actual GORM models. Storage owns the connection
// and bootstrap protocol, and never imports a business module.
func renderTables(plugins []buildmanifest.Plugin) ([]byte, error) {
	var code, providers, seeds strings.Builder
	var tenant string
	aliases := make(map[string]string)
	fmt.Fprintf(&code, "%spackage serverschema\nimport (\n%q\n", generated, "gorm.io/gorm")
	for _, p := range plugins {
		for _, name := range p.Schemas {
			alias := fmt.Sprintf("schema%d", len(aliases))
			aliases[name] = alias
			fmt.Fprintf(&code, "%s %q\n", alias, "github.com/cocofhu/grasp/"+name+"/schema")
			fmt.Fprintf(&providers, "tables=append(tables,%s.Tables()...)\n", alias)
		}
		if p.TenantProvider != "" {
			tenant = aliases[p.TenantProvider]
		}
		for _, seed := range p.Seeds {
			alias := aliases[seed]
			fmt.Fprintf(&seeds, "if err:=%s.SeedInstallation(db);err!=nil{return err}\n", alias)
		}
	}
	fmt.Fprintf(&code, ")\nfunc Tables() []any{\nvar tables []any\n%sreturn tables\n}\n", providers.String())
	fmt.Fprintf(&code, "func SeedInstallation(db *gorm.DB)error{\n%sreturn nil\n}\n", seeds.String())
	if tenant != "" {
		fmt.Fprintf(&code, "func TenantID(db *gorm.DB)(string,error){return %s.TenantID(db)}\n", tenant)
	}
	return format.Source([]byte(code.String()))
}
