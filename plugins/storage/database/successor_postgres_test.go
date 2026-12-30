package database_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestPostgresSuccessor(t *testing.T) {
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := serverschema.New().Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	// The provider list is a strict subset of the live catalog.
	old := database.NewSchema(serverschema.ProductID, serverschema.Tables()[:1], nil, nil)
	before, err := old.ExpectedFingerprintForTest(db)
	if err != nil {
		t.Fatal(err)
	}
	var current database.BootstrapForTest
	if err := db.First(&current).Error; err != nil {
		t.Fatal(err)
	}
	transition := strings.Join([]string{serverschema.ProductID, before, current.ProductID, current.Fingerprint}, ":")
	if ready, err := database.SchemaReadyForTest(old, db); ready || err == nil {
		t.Fatal("normal build accepted a newer installation")
	}
	if !old.AcceptsSuccessorForTest(db, transition) || old.AcceptsSuccessorForTest(db, "other:"+transition) {
		t.Fatal("expected only the pinned transition")
	}
	if err := db.Exec("CREATE TABLE unreviewed (id int)").Error; err != nil {
		t.Fatal(err)
	}
	if old.AcceptsSuccessorForTest(db, transition) {
		t.Fatal("accepted unreviewed extra table")
	}
}
