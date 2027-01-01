package serverschema

import (
	"context"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/settings"
)

const schema56 = "d709058eef3012ad654232cbb148541f7426f9c139bad4a1fa652a8086d4b789"

// Products and schema fingerprints vary independently. The shared Agent
// product shipped both with and without conversation_auto_titles.
func onlinePlan() database.OnlineUpgradePlan {
	const (
		schema46 = "440e59db010304e0a4a34baccd49ba1fe9da9db7e412b4d4aa5b4affde175dd7"
		schema55 = "7d4e4bd2d75813ea5df528fb5a57c4b5ff3639c768007dfbc8f169445cf0719f"
	)
	additions := ProjectUpgradeSources()
	return database.OnlineUpgradePlan{
		TargetProduct:     independentAgentProduct,
		TargetFingerprint: schema56,
		Sources: map[database.OnlineUpgradeSource][]string{
			{ProductID: rc1, Fingerprint: schema46}:                additions[rc1],
			{ProductID: sharedAgentProduct, Fingerprint: schema55}: additions[sharedAgentProduct],
			{ProductID: sharedAgentProduct, Fingerprint: schema56}: {},
		},
	}
}

// OnlineUpgradeTransitions includes metadata-only upgrades with no new tables.
func OnlineUpgradeTransitions() map[database.OnlineUpgradeSource][]string {
	return onlinePlan().SourcesFor(DataID)
}

// RequiresSharedAgentReview identifies the metadata-only change to independent Agents.
func RequiresSharedAgentReview(source database.OnlineUpgradeSource) bool {
	return source.ProductID == sharedAgentProduct && source.Fingerprint == schema56
}

// UpgradeOnline applies only the transitions reported by OnlineUpgradeTransitions.
func UpgradeOnline(ctx context.Context, cfg settings.DatabaseConfig) error {
	return New().UpgradeOnline(ctx, cfg, onlinePlan())
}
