// Package serverschema assembles the table set shared by startup and tests.
package serverschema

import (
	"fmt"
	"slices"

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

// Upgrade runs inside the database startup lock after additive migrations. The
// run update must precede every drop because MySQL commits DDL independently.
func Upgrade(db *gorm.DB) error {
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return err
	}
	retired := []string{"gate_share_visitor_conversations", "gate_share_preview_tickets", "gate_share_nonces", "gate_share_links", "react_conversations", "gates"}
	if !slices.ContainsFunc(retired, func(name string) bool { return slices.Contains(tables, name) }) {
		return nil
	}
	if err := runschema.RetireLegacyExecution(db); err != nil {
		return err
	}
	// The MySQL migrator's DropTable opens another connection. Issue each
	// statement on the connection that holds the schema lock instead.
	for _, name := range retired {
		if slices.Contains(tables, name) {
			if err := db.Exec("DROP TABLE IF EXISTS " + name).Error; err != nil {
				return fmt.Errorf("drop retired table %s: %w", name, err)
			}
		}
	}
	return nil
}
