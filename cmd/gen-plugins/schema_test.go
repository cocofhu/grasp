package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestDistinctOwnersCanUseTheSameDirectoryName(t *testing.T) {
	source, err := renderTables([]buildmanifest.Plugin{
		{Name: "alpha", Schemas: []string{"plugins/alpha/records"}},
		{Name: "beta", Schemas: []string{"plugins/beta/records"}, Seeds: []string{"plugins/beta/records"}, TenantProvider: "plugins/beta/records"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"schema0.Tables()", "schema1.Tables()", "schema1.SeedInstallation(db)", "schema1.TenantID(db)"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("missing %s in generated schema", want)
		}
	}
}

func TestProductID(t *testing.T) {
	id := func(p buildmanifest.Plugin, tools ...string) string {
		t.Helper()
		result, err := productID([]buildmanifest.Plugin{p}, tools)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	p := buildmanifest.Plugin{Name: "agent", Version: "1"}
	base := id(p)
	p.Description = "new copy"
	if base != id(p) || len(base) != 64 {
		t.Fatal("unstable contract")
	}
	if base == id(p, "new-tool") {
		t.Fatal("coding tool was ignored")
	}
	p.Parts = []string{"new-source"}
	if base == id(p) {
		t.Fatal("optional source was ignored")
	}
}
