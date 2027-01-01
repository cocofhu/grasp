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
func renderTables(plugins []buildmanifest.Plugin, selection buildmanifest.Selection) ([]byte, error) {
	var code, seeds strings.Builder
	var tenant string
	fmt.Fprintf(&code, "%spackage serverschema\nimport (\n%q\n\n", generated, "gorm.io/gorm")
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
	id, err := productID(plugins, selection.CodingTools)
	if err != nil {
		return nil, err
	}
	dataID, err := dataContractID(plugins, selection.DataID)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&code, "const ProductID = %q\n", id)
	fmt.Fprintf(&code, "const DataID = %q\n", dataID)
	fmt.Fprintln(&code, "// CompatibleDataIDs lists equivalent IDs from installations predating DataID.")
	fmt.Fprintln(&code, "func CompatibleDataIDs() []string { return []string{")
	for _, alias := range selection.CompatibleDataIDs {
		fmt.Fprintf(&code, "%q,\n", alias)
	}
	fmt.Fprintln(&code, "} }")
	return format.Source([]byte(code.String()))
}

// Shipped profiles explicitly name their persistent data contract. Custom
// selections without a pin derive an isolated ID from their selected providers.
func dataContractID(plugins []buildmanifest.Plugin, declared string) (string, error) {
	if declared != "" {
		return declared, nil
	}
	type provider struct {
		Name, Tenant          string
		Parts, Schemas, Seeds []string
	}
	selected := make([]provider, len(plugins))
	for i, p := range plugins {
		selected[i] = provider{p.Name, p.TenantProvider, p.Parts, p.Schemas, p.Seeds}
	}
	data, err := json.Marshal(selected)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// ProductID describes the build's public capabilities for release diagnostics.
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
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
