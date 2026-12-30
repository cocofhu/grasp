package database_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

const onlineRC1 = "b5d10fd23599ff81e5a38730704da9fbb03011764072cafa283e99e1b1ebbe9a"

func onlineSource(t *testing.T, product string) (config.DatabaseConfig, *gorm.DB, any) {
	t.Helper()
	additions := serverschema.OnlineUpgradeSources()[product]
	if len(additions) == 0 {
		t.Skip("only the reviewed full product supports this transition")
	}
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	var old []any
	var added any
	cache := &sync.Map{}
	for _, model := range serverschema.Tables() {
		table, err := schema.Parse(model, cache, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(additions, table.Table) {
			added = model
		} else {
			old = append(old, model)
		}
	}
	db, err := database.NewSchema(product, old, serverschema.SeedInstallation, serverschema.TenantID).Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	cfg.TenantID = database.TenantID(db)
	return cfg, db, added
}

func TestOnlineUpgradePostgres(t *testing.T) {
	for _, source := range []string{onlineRC1, serverschema.ProductID} {
		t.Run(source[:8], func(t *testing.T) {
			cfg, db, _ := onlineSource(t, source)
			// A transaction using an existing table can survive the DDL commit.
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec("UPDATE installations SET account_revision = 42 WHERE id = 1").Error; err != nil {
					return err
				}
				return serverschema.UpgradeOnline(t.Context(), cfg)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := serverschema.UpgradeOnline(t.Context(), cfg); err != nil {
				t.Fatalf("retry: %v", err)
			}
			current, err := serverschema.New().OpenExisting(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := database.Close(current); err != nil {
					t.Error(err)
				}
			}()
			var revision int
			if err := current.Raw("SELECT account_revision FROM installations WHERE id = 1").Scan(&revision).Error; err != nil {
				t.Fatal(err)
			}
			if revision != 42 || database.TenantID(current) != cfg.TenantID {
				t.Fatal("lost installation data")
			}
		})
	}
}

func TestOnlineUpgradeRejectsDrift(t *testing.T) {
	cfg, db, added := onlineSource(t, onlineRC1)
	wrong := cfg
	wrong.TenantID = "wrong"
	if err := serverschema.UpgradeOnline(t.Context(), wrong); err == nil {
		t.Fatal("wrong tenant accepted")
	}
	if err := db.Migrator().CreateTable(added); err != nil {
		t.Fatal(err)
	}
	if err := serverschema.UpgradeOnline(t.Context(), cfg); err == nil {
		t.Fatal("partial migration accepted")
	}
	if err := serverschema.New().UpgradeAdditive(cfg, serverschema.ProjectUpgradeSources()); err != nil {
		t.Fatalf("offline repair: %v", err)
	}
	if err := db.Exec("CREATE TABLE unexpected (id integer)").Error; err != nil {
		t.Fatal(err)
	}
	if err := serverschema.UpgradeOnline(t.Context(), cfg); err == nil {
		t.Fatal("target drift accepted")
	}
}

func TestOnlineUpgradeRollsBackOnConflict(t *testing.T) {
	cfg, db, added := onlineSource(t, onlineRC1)
	// Block the final metadata write after the new tables have been created.
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT id FROM grasp_bootstrap WHERE id=1 FOR UPDATE").Error; err != nil {
			return err
		}
		return serverschema.UpgradeOnline(t.Context(), cfg)
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("expected bounded lock wait: %v", err)
	}
	if db.Migrator().HasTable(added) {
		t.Fatal("DDL was not rolled back")
	}
	if err := serverschema.UpgradeOnline(t.Context(), cfg); err != nil {
		t.Fatalf("retry: %v", err)
	}
}
