package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/format"
	"slices"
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
// and bootstrap protocol, and never imports a business module.
func renderTables(plugins []buildmanifest.Plugin, codingTools []string) ([]byte, error) {
	var code, seeds strings.Builder
	var tenant string
	fmt.Fprintf(&code, "%spackage serverschema\nimport (\n%q\n", generated, "gorm.io/gorm")
	aliases := writeProviders(&code, plugins, false)
	for _, p := range plugins {
		if p.TenantProvider != "" {
			tenant = aliases[p.TenantProvider]
		}
		for _, seed := range p.Seeds {
			alias := aliases[seed]
			fmt.Fprintf(&seeds, "if err:=%s.SeedInstallation(db);err!=nil{return err}\n", alias)
		}
	}
	fmt.Fprintf(&code, "func SeedInstallation(db *gorm.DB)error{\n%sreturn nil\n}\n", seeds.String())
	if tenant != "" {
		fmt.Fprintf(&code, "func TenantID(db *gorm.DB)(string,error){return %s.TenantID(db)}\n", tenant)
	}
	id, err := productID(plugins, codingTools)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&code, "const ProductID = %q\n", id)
	return format.Source([]byte(code.String()))
}

// HTTP 1.0.0 shipped the picker unconditionally. The exact split pair
// has the same installed contract. Keep the real selection in profile.json.
// HTTP alone, new versions and any changes to the picker contract remain
// distinct. Database startup still requires an exact product ID match.
func installedPlugins(plugins []buildmanifest.Plugin) []buildmanifest.Plugin {
	const (
		httpPlugin        = "http"
		pageHarnessPlugin = "page-harness"
		builtInVersion    = "1.0.0"
		splitVersion      = "1.1.0"
	)
	http := slices.IndexFunc(plugins, func(p buildmanifest.Plugin) bool { return p.Name == httpPlugin && p.Version == splitVersion })
	picker := slices.IndexFunc(plugins, func(p buildmanifest.Plugin) bool {
		return p.Name == pageHarnessPlugin && p.Version == builtInVersion &&
			slices.Equal(p.Routes, []string{"GET /preview-pick.js"}) &&
			len(p.Parts) == 0 && len(p.Provides) == 0 && len(p.Tools) == 0
	})
	if http < 0 || picker < 0 {
		return plugins
	}
	installed := slices.Clone(plugins)
	installed[http].Version = builtInVersion
	return slices.Delete(installed, picker, picker+1)
}

// Bind the installed product to its public capabilities, not source paths,
// descriptions or build timestamps. Version changes signal contract changes.
func productID(plugins []buildmanifest.Plugin, codingTools []string) (string, error) {
	type contract struct {
		Name, Version           string
		Parts, Routes, Provides []string
		Tools                   []buildmanifest.Tool
	}
	var selected []contract
	for _, p := range installedPlugins(plugins) {
		selected = append(selected, contract{p.Name, p.Version, p.Parts, p.Routes, p.Provides, p.Tools})
	}
	data, err := json.Marshal(struct {
		Plugins     []contract
		CodingTools []string
	}{selected, codingTools})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
