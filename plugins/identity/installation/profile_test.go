package installation_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/installationtest"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

func TestInstallationProfileReader(t *testing.T) {
	t.Run("storage", func(t *testing.T) {
		installationtest.CheckProfileReader(t, func(t *testing.T, profile *installationapi.Profile) installationapi.ProfileReader {
			t.Helper()
			db, err := databasetest.OpenSQLite(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = sqlDB.Close() })
			if err = db.Delete(&installationschema.Setting{}, map[string]any{"key": installationschema.KeySystemName}).Error; err != nil {
				t.Fatal(err)
			}
			if profile != nil {
				for key, value := range map[string]string{
					installationschema.KeySystemName:              profile.Name,
					installationschema.KeySystemDescription:       profile.Description,
					installationschema.KeyUnknownModelDisplayName: profile.UnknownModelDisplayName,
				} {
					if err = db.Create(&installationschema.Setting{
						Key: key, Value: value, CreatedAt: profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
					}).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			return installation.New(db)
		})
	})
	t.Run("fake", func(t *testing.T) {
		installationtest.CheckProfileReader(t, func(_ *testing.T, profile *installationapi.Profile) installationapi.ProfileReader {
			return installationtest.ProfileReader{Profile: profile}
		})
	})
}
