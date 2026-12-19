package installation_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/installation"
	installationapi "github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestInstallationMissingRowReportsError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "installation.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := installation.New(db)
	if ws, err := svc.Installation(); err != nil || ws.ID != models.InstallationID {
		t.Fatalf("%+v %v", ws, err)
	}
	if err = db.Delete(&models.InstallationProfile{}, "id = ?", models.InstallationID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Installation(); !errors.Is(err, installationapi.ErrInstallationMissing) {
		t.Fatal(err)
	}
}
