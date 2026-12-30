package database

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// OnlineUpgradePlan pins both ends of a reviewed PostgreSQL transition.
// Different schemas can have the same product ID.
type OnlineUpgradePlan struct {
	TargetProduct      string
	TargetFingerprint  string
	SourceFingerprints map[string]string
	Additions          map[string][]string
}

// SourcesFor exposes only the transitions reviewed for this full build.
// Check the embedded catalog too, since a schema change need not change the product.
func (p OnlineUpgradePlan) SourcesFor(product string) map[string][]string {
	full, err := contracts.ReadFile("testdata/schema/postgres.golden")
	if err != nil || product != p.TargetProduct || fingerprint(string(full)) != p.TargetFingerprint {
		return nil
	}
	sources := make(map[string][]string)
	for id := range p.SourceFingerprints {
		if tables := p.Additions[id]; len(tables) > 0 {
			sources[id] = tables
		}
	}
	return sources
}

// UpgradeOnline creates new tables and advances the installation record in
// the same PostgreSQL transaction. It never initializes or repairs a database.
func (s *Schema) UpgradeOnline(ctx context.Context, cfg config.DatabaseConfig, plan OnlineUpgradePlan) error {
	if cfg.Driver != config.DatabaseDriverPostgres || cfg.Connector != nil {
		return errors.New("online upgrade requires PostgreSQL")
	}
	if strings.TrimSpace(cfg.TenantID) == "" {
		return errors.New("online upgrade requires a pinned tenant")
	}
	sources := plan.SourcesFor(s.productID)
	if len(sources) == 0 {
		return errors.New("unsupported online upgrade target")
	}
	db, err := connect(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = Close(db) }()
	return withPostgresSchemaLock(db.WithContext(ctx), true, func(tx *gorm.DB) error {
		return s.upgradePinned(tx, cfg, sources, &plan)
	})
}

func (p OnlineUpgradePlan) checkSource(state bootstrap, actual snapshot, extras []string) error {
	for _, name := range extras {
		if _, exists := actual[name]; exists {
			return errors.New("online upgrade requires all new tables to be absent")
		}
	}
	want := p.SourceFingerprints[state.ProductID]
	if state.Fingerprint != want || fingerprint(actual.String()) != want {
		return errors.New("unexpected online upgrade source schema")
	}
	return nil
}
