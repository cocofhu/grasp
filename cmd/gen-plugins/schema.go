package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/format"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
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

// Bind the installed product to its public capabilities, not source paths,
// descriptions or build timestamps. Version changes signal contract changes.
func productID(plugins []buildmanifest.Plugin, codingTools []string) (string, error) {
	type contract struct {
		Name, Version           string
		Parts, Routes, Provides []string
		Tools                   []buildmanifest.Tool
	}
	var selected []contract
	for _, p := range plugins {
		// Concat copies the manifest and gives omitted and empty declarations
		// the same nil encoding. Only routes are unordered ownership claims.
		routes := slices.Concat(p.Routes)
		slices.Sort(routes)
		selected = append(selected, contract{p.Name, p.Version, slices.Concat(p.Parts), routes, slices.Concat(p.Provides), slices.Concat(p.Tools)})
	}
	// Tool selection is a set. Preserve nil for products using the defaults.
	codingTools = slices.Clone(codingTools)
	slices.Sort(codingTools)
	// The catalog includes every known backend even in filtered builds.
	// Preserve the existing default contract for an explicit complete set.
	all := clicatalog.Backends()
	if slices.EqualFunc(codingTools, all, func(id string, backend clicatalog.Backend) bool { return id == string(backend) }) {
		codingTools = nil
	}
	data, err := json.Marshal(struct {
		Plugins     []contract
		CodingTools []string
	}{selected, codingTools})
	if err != nil {
		return "", err
	}
	return installedProductID(fmt.Sprintf("%x", sha256.Sum256(data))), nil
}

// Preserve the exact installation IDs of the four contracts shipped before
// route normalization (f9aa97292, 2026-12-24). Match the whole contract, never
// just a profile name. Keep these pairs frozen until support for databases
// created by those builds ends. New contracts use the canonical ID directly.
func installedProductID(canonical string) string {
	previous := map[string]string{
		"f38a0c4d78798fdb158fa810570ce8c58f1167a4b58ed85a6024d0b0f933fe36": "ae40b8c21750ca08186647d11f774c08f223eec02f27c2c81c868e0b1a164594", // full
		"5ea565daa77c888c59eb65793acfbb59037ea6f8d3ca8558dad96755ba84fa75": "21acd056b98d08163ca2b6a7047cda5a07fac4ce8ff2b1c3dd73053fd8958352", // development
		"74704e8a49057912a8c6ee0bba3742baa0dcccfa575e4e0a7c6e4e7c95dc8510": "6037d5010cd5a152d8c4dfdf356ca1e5a30653eb801a559566abdefcc92b86ad", // headless
		"bf0a357bf7b7ec4d00d57dea6ae64e2f3e90cec45ea8bf4bbd252c9d3489ab2e": "16a6e12a14de15c317cd0ceea0cb00df99ece44bc826041238b4a16cc3bdd1c5", // minimal
	}
	if id, ok := previous[canonical]; ok {
		return id
	}
	return canonical
}
