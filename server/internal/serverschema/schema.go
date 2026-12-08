// Package serverschema assembles the table set shared by startup and tests.
package serverschema

import (
	credentialschema "github.com/cocofhu/grasp/internal/credential/schema"
	identityschema "github.com/cocofhu/grasp/internal/identity/schema"
	modelconfigschema "github.com/cocofhu/grasp/internal/modelconfig/schema"
	"github.com/cocofhu/grasp/internal/models"
	previewschema "github.com/cocofhu/grasp/internal/preview/schema"
	projectschema "github.com/cocofhu/grasp/internal/project/schema"
	runschema "github.com/cocofhu/grasp/internal/run/schema"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	shareschema "github.com/cocofhu/grasp/internal/share/schema"
	soloschema "github.com/cocofhu/grasp/internal/solo/schema"
	ledgerschema "github.com/cocofhu/grasp/internal/tokenledger/schema"
	workflowschema "github.com/cocofhu/grasp/internal/workflow/schema"
	changesschema "github.com/cocofhu/grasp/internal/workspacechanges/schema"
	"gorm.io/gorm"
)

// Tables returns the model registrations in production migration order.
func Tables() []any {
	identityTables, sshKeyTables := identityschema.Tables()
	return models.AllModels(ledgerschema.Tables(), changesschema.Tables(), shareschema.Tables(), identityTables, sshKeyTables, credentialschema.Tables(), modelconfigschema.Tables(), projectschema.Tables(), workflowschema.Tables(), runschema.References(), sandboxschema.Tables(), soloschema.Tables(), previewschema.LiveSession())
}

// SeedInstallation supplies the identity seed for fresh database startup.
func SeedInstallation(db *gorm.DB) error { return identityschema.SeedInstallation(db) }
