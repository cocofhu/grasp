// Package serverschema assembles the table set shared by startup and tests.
package serverschema

import (
	"slices"

	"gorm.io/gorm"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	credentialschema "github.com/cocofhu/grasp/internal/credential/schema"
	identityschema "github.com/cocofhu/grasp/internal/identity/schema"
	installationschema "github.com/cocofhu/grasp/internal/installation/schema"
	modelconfigschema "github.com/cocofhu/grasp/internal/modelconfig/schema"
	"github.com/cocofhu/grasp/internal/models"
	projectschema "github.com/cocofhu/grasp/internal/projects/schema"
	repositoryschema "github.com/cocofhu/grasp/internal/repositories/schema"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	shareschema "github.com/cocofhu/grasp/internal/share/schema"
	ledgerschema "github.com/cocofhu/grasp/internal/tokenledger/schema"
	changesschema "github.com/cocofhu/grasp/internal/workspacechanges/schema"
)

// Tables returns the model registrations for a fresh installation.
func Tables() []any {
	identityTables, sshKeyTables := identityschema.Tables()
	return models.AllModels(ledgerschema.Tables(), changesschema.Tables(), shareschema.Tables(), identityTables, sshKeyTables, credentialschema.Tables(), modelconfigschema.Tables(), slices.Concat(repositoryschema.Tables(), projectschema.Tables()), sandboxschema.Tables(), conversationschema.Tables())
}

// SeedInstallation runs the owning modules' idempotent seeds during bootstrap.
func SeedInstallation(db *gorm.DB) error {
	if err := installationschema.SeedInstallation(db); err != nil {
		return err
	}
	return identityschema.SeedInstallation(db)
}
