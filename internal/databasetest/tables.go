package databasetest

import "github.com/cocofhu/grasp/internal/serverschema"

// Tables uses exactly the schema supplied by the selected providers.
func Tables() []any { return serverschema.Tables() }
