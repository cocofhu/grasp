package credential_test

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/installationtest"
)

func createInstallationFixture(db *gorm.DB, name, description string) (installationapi.Profile, error) {
	if err := installationtest.SeedProfile(db, name, description); err != nil {
		return installationapi.Profile{}, err
	}
	return installation.New(db).Installation()
}
