package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Unit tests, architecture checks and schema snapshots cover all providers
// on disk. Production uses only the selected providers in serverschema.
func renderRepositoryTables(root string) ([]byte, error) {
	plugins, err := buildmanifest.RepositorySchemaProviders(root)
	if err != nil {
		return nil, err
	}
	var code strings.Builder
	fmt.Fprintf(&code, "%spackage databasetest\nimport (\n", generated)
	writeProviders(&code, plugins, true)
	return format.Source([]byte(code.String()))
}

func writeProviders(code *strings.Builder, plugins []buildmanifest.Plugin, repository bool) map[string]string {
	var providers strings.Builder
	aliases := make(map[string]string)
	for _, p := range plugins {
		for _, name := range p.Schemas {
			alias := fmt.Sprintf("schema%d", len(aliases))
			aliases[name] = alias
			fmt.Fprintf(code, "%s %q\n", alias, "github.com/cocofhu/grasp/"+name+"/schema")
			if repository {
				fmt.Fprintf(&providers, "visit(%q, %s.Tables())\n", name+"/schema", alias)
			} else {
				fmt.Fprintf(&providers, "tables=append(tables,%s.Tables()...)\n", alias)
			}
		}
	}
	if repository {
		fmt.Fprintf(code, ")\nfunc visitSchemas(visit func(string,[]any)){\n%s}\n", providers.String())
	} else {
		fmt.Fprintf(code, ")\nfunc Tables() []any{\nvar tables []any\n%sreturn tables\n}\n", providers.String())
	}
	return aliases
}

// Schema packages publish the actual GORM models. Storage owns the connection
// and schema migration, and never imports a business module.
func renderTables(plugins []buildmanifest.Plugin) ([]byte, error) {
	var code, seeds strings.Builder
	fmt.Fprintf(&code, "%spackage serverschema\nimport (\n%q\n\n", generated, "gorm.io/gorm")
	aliases := writeProviders(&code, plugins, false)
	for _, p := range plugins {
		for _, seed := range p.Seeds {
			alias := aliases[seed]
			fmt.Fprintf(&seeds, "if err:=%s.Seed(db);err!=nil{return err}\n", alias)
		}
	}
	fmt.Fprintf(&code, "func Seed(db *gorm.DB)error{\n%sreturn nil\n}\n", seeds.String())
	return format.Source([]byte(code.String()))
}
