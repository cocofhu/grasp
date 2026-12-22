// Package serverschema assembles the table set shared by startup and tests.
package serverschema

import (
	"slices"

	"gorm.io/gorm"

	artifactschema "github.com/cocofhu/grasp/internal/artifact/schema"
	auditschema "github.com/cocofhu/grasp/internal/audit/schema"
	changeschema "github.com/cocofhu/grasp/internal/changes/schema"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	credentialschema "github.com/cocofhu/grasp/internal/credential/schema"
	identityschema "github.com/cocofhu/grasp/internal/identity/schema"
	installationschema "github.com/cocofhu/grasp/internal/installation/schema"
	modelconfigschema "github.com/cocofhu/grasp/internal/modelconfig/schema"
	notificationschema "github.com/cocofhu/grasp/internal/notification/schema"
	previewschema "github.com/cocofhu/grasp/internal/preview/schema"
	projectsschema "github.com/cocofhu/grasp/internal/projects/schema"
	repositoriesschema "github.com/cocofhu/grasp/internal/repositories/schema"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	shareschema "github.com/cocofhu/grasp/internal/share/schema"
	tokenledgerschema "github.com/cocofhu/grasp/internal/tokenledger/schema"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// Tables collects the tables each module defines for a fresh installation.
func Tables() []any {
	identity, sshKeys := identityschema.Tables()
	return slices.Concat(
		installationschema.ProfileTables(),
		artifactschema.Tables(),
		sandboxschema.Tables(),
		installationschema.SettingsTables(),
		identity,
		changeschema.Tables(),
		previewschema.Tables(),
		auditschema.Tables(),
		credentialschema.Tables(),
		modelconfigschema.Tables(),
		shareschema.Tables(),
		notificationschema.Tables(),
		tokenledgerschema.Tables(),
		repositoriesschema.Tables(),
		projectsschema.Tables(),
		conversationschema.Tables(),
		turnqueueschema.Tables(),
		sshKeys,
	)
}

// SeedInstallation runs the owning modules' idempotent seeds during bootstrap.
func SeedInstallation(db *gorm.DB) error {
	if err := installationschema.SeedInstallation(db); err != nil {
		return err
	}
	return identityschema.SeedInstallation(db)
}
