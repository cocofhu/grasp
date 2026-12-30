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
	if ProductID != plan.TargetProduct {
		if OnlineUpgradeSources() != nil {
			t.Fatal("online upgrade enabled outside the reviewed profile")
		}
		return
	}
	sources := OnlineUpgradeSources()
	if len(sources) != 2 {
		t.Fatalf("expected the two reviewed sources, got %v", sources)
	}
	for id, tables := range sources {
		if len(plan.SourceFingerprints[id]) != 64 || !slices.Equal(tables, ProjectUpgradeSources()[id]) {
			t.Fatalf("unreviewed source %q: %v", id, tables)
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
