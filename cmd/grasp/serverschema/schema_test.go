package serverschema_test

import (
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
)

func TestTableRegistration(t *testing.T) {
	// The physical table names are an independent contract in each owner
	// manifest. A new model must be declared, even when the build omits it.
	providers, err := buildmanifest.RepositorySchemaProviders("../../..")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, p := range providers {
		if len(p.Tables) == 0 {
			t.Fatalf("plugin %s declares schemas but no tables", p.Name)
		}
		if plugintest.Selected(p.Name) && (p.Name != "page-harness" || plugintest.Selected("web")) {
			want = append(want, p.Tables...)
		}
	}
	cache := &sync.Map{}
	models := serverschema.Tables()
	if len(databasetest.Tables()) < len(models) {
		t.Fatal("product tables missing from the provider test fixture")
	}
	got := make([]string, 0, len(models))
	for _, model := range models {
		definition, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, definition.Table)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("GORM registration = %v, want %v", got, want)
	}
}
