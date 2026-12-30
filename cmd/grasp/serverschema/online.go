package serverschema

import (
	"context"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/settings"
)

// The 55- and 56-table builds share a product ID. Both the product and
// PostgreSQL fingerprint must match the reviewed full installations.
func onlinePlan() database.OnlineUpgradePlan {
	const full = "2fff8fb6fdcc8e1bbaf1a1d92107dfc36719b81830a27d97ff091cb0abd5f255"
	const rc1 = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	return database.OnlineUpgradePlan{
		TargetProduct:     full,
		TargetFingerprint: "d709058eef3012ad654232cbb148541f7426f9c139bad4a1fa652a8086d4b789",
		SourceFingerprints: map[string]string{
			rc1:  "440e59db010304e0a4a34baccd49ba1fe9da9db7e412b4d4aa5b4affde175dd7",
			full: "7d4e4bd2d75813ea5df528fb5a57c4b5ff3639c768007dfbc8f169445cf0719f",
		},
		Additions: ProjectUpgradeSources(),
	}
}

// OnlineUpgradeSources reports the online subset for release tooling.
func OnlineUpgradeSources() map[string][]string {
	return onlinePlan().SourcesFor(ProductID)
}

// UpgradeOnline applies only the transitions reported by OnlineUpgradeSources.
func UpgradeOnline(ctx context.Context, cfg settings.DatabaseConfig) error {
	return New().UpgradeOnline(ctx, cfg, onlinePlan())
}
