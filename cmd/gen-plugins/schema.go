package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Schema packages publish the actual GORM models. Storage owns the connection
// and bootstrap protocol, and never imports a business module.
func renderTables(plugins []buildmanifest.Plugin, codingTools []string) ([]byte, error) {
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
