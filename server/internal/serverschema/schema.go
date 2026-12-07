// Package serverschema assembles the table set shared by startup and tests.
package serverschema

import (
	"github.com/cocofhu/grasp/internal/models"
	ledgerschema "github.com/cocofhu/grasp/internal/tokenledger/schema"
	changesschema "github.com/cocofhu/grasp/internal/workspacechanges/schema"
)

// Tables returns the model registrations in production migration order.
func Tables() []any {
	return models.AllModels(ledgerschema.Tables(), changesschema.Tables())
}
