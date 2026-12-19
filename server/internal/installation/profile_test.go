package installation_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/installation"
	"github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/installation/installationtest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestInstallationProfileReader(t *testing.T) {
	t.Run("storage", func(t *testing.T) {
		installationtest.CheckProfileReader(t, func(t *testing.T, profile *api.Profile) api.ProfileReader {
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
			if err = db.Delete(&models.InstallationProfile{}, "id = ?", models.InstallationID).Error; err != nil {
				t.Fatal(err)
			}
			if profile != nil {
				if err = db.Create(&models.InstallationProfile{
					ID: profile.ID, Name: profile.Name, Description: profile.Description,
					UnknownModelDisplayName: profile.UnknownModelDisplayName,
					CreatedAt:               profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
				}).Error; err != nil {
					t.Fatal(err)
				}
			}
			return installation.New(db)
		})
	})
	t.Run("fake", func(t *testing.T) {
		installationtest.CheckProfileReader(t, func(_ *testing.T, profile *api.Profile) api.ProfileReader {
			return installationtest.ProfileReader{Profile: profile}
		})
	})
}
