// Package serverschema combines the selected table providers and seeds.
package serverschema

import "github.com/cocofhu/grasp/plugins/storage/database"

// New supplies the same contract to the server and offline commands.
func New() *database.Schema {
	schema := database.NewSchema(ProductID, Tables(), SeedInstallation, TenantID)
	// The full RC1 product differs only by the additive workspace rename
	// route. Pin both ends so a future contract change cannot inherit this.
	const rc1 = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"
	const rename = "8729584a7e3fdebb7207ceb9f74ad3a49d95bda4d6b2fc6a6670d36410851526"
	if ProductID == rename {
		return schema.WithPreviousProduct(rc1)
	}
	return schema
}
