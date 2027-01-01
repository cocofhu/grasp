package serverschema

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestOnlineUpgradeSources(t *testing.T) {
	plan := onlinePlan()
	if plan.SourcesFor("another-product") != nil {
		t.Fatal("unreviewed target product accepted")
	}
	if ProductID != projectRenameProduct {
		if OnlineUpgradeSources() != nil || OnlineUpgradeTransitions() != nil {
			t.Fatal("online upgrade enabled outside the reviewed profile")
		}
		return
	}
	sources := OnlineUpgradeSources()
	if len(sources) != 2 {
		t.Fatalf("expected the two reviewed sources, got %v", sources)
	}
	for id, tables := range sources {
		if !slices.Equal(tables, ProjectUpgradeSources()[id]) {
			t.Fatalf("unreviewed source %q: %v", id, tables)
		}
	}
	transitions := OnlineUpgradeTransitions()
	if len(transitions) != 5 {
		t.Fatalf("expected all five reviewed sources, got %v", transitions)
	}
	for source, tables := range transitions {
		if len(source.Fingerprint) != 64 {
			t.Fatal("invalid source fingerprint")
		}
		if len(tables) == 0 {
			if (source.ProductID != sharedAgentProduct && source.ProductID != independentAgentProduct && source.ProductID != previewRemovalProduct) || source.Fingerprint != plan.TargetFingerprint {
				t.Fatalf("unreviewed contract transition: %v", source)
			}
		} else if !slices.Equal(tables, sources[source.ProductID]) {
			t.Fatalf("inconsistent additions for %v", source)
		}
	}
	plan.TargetFingerprint = "changed"
	if plan.SourcesFor(ProductID) != nil {
		t.Fatal("unreviewed target fingerprint accepted")
	}
}

func TestOnlineUpgradeRequiresPinnedPostgres(t *testing.T) {
	for _, cfg := range []settings.DatabaseConfig{
		{Driver: settings.DatabaseDriverMySQL, TenantID: "tenant"},
		{Driver: settings.DatabaseDriverPostgres},
		{Driver: settings.DatabaseDriverPostgres, TenantID: "  "},
	} {
		if err := UpgradeOnline(t.Context(), cfg); err == nil {
			t.Fatal("accepted unpinned or unsupported database")
		}
	}
}
