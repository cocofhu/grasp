package installation_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

func TestInstallationMissingRowReportsError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "installation.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := installation.New(db)
	if ws, err := svc.Installation(); err != nil || ws.Name != installationschema.DefaultInstallationName {
		t.Fatalf("%+v %v", ws, err)
	}
	if err = db.Delete(&installationschema.Setting{}, map[string]any{"key": installationschema.KeySystemName}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Installation(); !errors.Is(err, installationapi.ErrInstallationMissing) {
		t.Fatal(err)
	}
	name := "updated"
	if _, err = svc.Update(installationapi.InstallationPatch{Name: &name}); !errors.Is(err, installationapi.ErrInstallationMissing) {
		t.Fatalf("update without a profile: %v", err)
	}
}
