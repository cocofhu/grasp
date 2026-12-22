// Package serverschema combines the selected table providers and seeds.
package serverschema

import "github.com/cocofhu/grasp/plugins/storage/database"

// New supplies the same contract to the server and offline commands.
func New() *database.Schema {
	return database.NewSchema(ProductID, Tables(), SeedInstallation, TenantID)
}
