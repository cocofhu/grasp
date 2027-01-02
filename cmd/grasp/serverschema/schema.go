// Package serverschema assembles the selected plugins' database tables.
package serverschema

import "github.com/cocofhu/grasp/plugins/storage/database"

func New() *database.Schema {
	return database.NewSchema(Tables(), Seed)
}
