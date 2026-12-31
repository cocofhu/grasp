package database

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// OnlineUpgradeSource identifies one reviewed installation. Neither field
// alone distinguishes all released versions.
type OnlineUpgradeSource struct {
	ProductID   string
	Fingerprint string
}

// OnlineUpgradePlan pins both ends of a reviewed PostgreSQL transition.
type OnlineUpgradePlan struct {
	TargetProduct     string
	TargetFingerprint string
	Sources           map[OnlineUpgradeSource][]string
}

// SourcesFor exposes only the transitions reviewed for this full build.
// Check the embedded catalog too, since a schema change need not change the product.
func (p OnlineUpgradePlan) SourcesFor(product string) map[OnlineUpgradeSource][]string {
	full, err := contracts.ReadFile("testdata/schema/postgres.golden")
	if err != nil || product != p.TargetProduct || fingerprint(string(full)) != p.TargetFingerprint {
		return nil
	}
	return p.Sources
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
	if len(plan.SourcesFor(s.productID)) == 0 {
		return errors.New("unsupported online upgrade target")
	}
	db, err := connect(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = Close(db) }()
	return withPostgresSchemaLock(db.WithContext(ctx), true, func(tx *gorm.DB) error {
		return s.upgradePinned(tx, cfg, nil, &plan)
	})
}

func (p OnlineUpgradePlan) additions(state bootstrap, actual snapshot) ([]string, error) {
	extras, ok := p.Sources[OnlineUpgradeSource{ProductID: state.ProductID, Fingerprint: state.Fingerprint}]
	if !ok || fingerprint(actual.String()) != state.Fingerprint {
		return nil, errors.New("unexpected online upgrade source schema")
	}
	for _, name := range extras {
		if _, exists := actual[name]; exists {
			return nil, errors.New("online upgrade requires all new tables to be absent")
		}
	}
	return extras, nil
}
