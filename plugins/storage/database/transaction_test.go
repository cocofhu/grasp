package database_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type transactionProbe struct{ ID int }

func TestHandleJoinsTransactionAndPreservesSavepoints(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			checkHandleTransaction(t, fixture.driver, fixture.dsn)
		})
	}
}

func checkHandleTransaction(t *testing.T, driver config.DatabaseDriver, dsn func(*testing.T) string) {
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "transaction.db")}
	if dsn != nil {
		cfg.DSN = dsn(t)
	}
	db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(db); err != nil {
			t.Error(err)
		}
	})
	if err := db.Migrator().CreateTable(&transactionProbe{}); err != nil {
		t.Fatal(err)
	}
	handle := database.NewHandle(db)
	if handle.For(t.Context()) != db {
		t.Fatal("handle did not return its ordinary connection")
	}
	if err := db.Create(&transactionProbe{ID: 1}).Error; err != nil {
		t.Fatal(err)
	}

	rollback := errors.New("roll back transaction")
	err = db.Transaction(func(outer *gorm.DB) error {
		ctx := database.WithTx(t.Context(), outer)
		if handle.For(t.Context()) != db {
			t.Fatal("base connection changed inside a caller transaction")
		}
		if handle.For(ctx) != outer {
			t.Fatal("store did not receive the exact outer transaction")
		}
		if err := handle.For(ctx).Create(&transactionProbe{ID: 2}).Error; err != nil {
			return err
		}
		assertSavepointRollback(t, ctx, handle, rollback)
		assertTransactionRows(t, handle.For(ctx), 1, 2)
		if err := handle.For(ctx).Transaction(func(inner *gorm.DB) error {
			innerCtx := database.WithTx(ctx, inner)
			return handle.For(innerCtx).Create(&transactionProbe{ID: 4}).Error
		}); err != nil {
			return err
		}
		assertTransactionRows(t, handle.For(ctx), 1, 2, 4)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("outer transaction error = %v", err)
	}
	assertTransactionRows(t, handle.For(t.Context()), 1)
}

func assertSavepointRollback(t *testing.T, ctx context.Context, handle database.Handle, rollback error) {
	t.Helper()
	err := handle.For(ctx).Transaction(func(inner *gorm.DB) error {
		innerCtx := database.WithTx(ctx, inner)
		if handle.For(innerCtx) != inner {
			t.Fatal("store did not receive the exact nested transaction")
		}
		if err := handle.For(innerCtx).Create(&transactionProbe{ID: 3}).Error; err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("nested transaction error = %v", err)
	}
}

func assertTransactionRows(t *testing.T, db *gorm.DB, want ...int) {
	t.Helper()
	var got []int
	if err := db.Model(&transactionProbe{}).Order("id").Pluck("id", &got).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("transaction rows = %v, want %v", got, want)
	}
}
