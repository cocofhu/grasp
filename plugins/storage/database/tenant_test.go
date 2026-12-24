package database_test

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func TestTenantBoundaries(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) { verifyTenantBoundary(t, driver) })
	}
}
func verifyTenantBoundary(t *testing.T, driver config.DatabaseDriver) {
	t.Helper()
	cfg := config.DatabaseConfig{Driver: driver}
	switch driver {
	case config.DatabaseDriverMySQL:
		cfg.DSN = databasetest.MySQLDSN(t)
	case config.DatabaseDriverPostgres:
		cfg.DSN = databasetest.PostgresDSN(t)
	default:
		cfg.Connector = databasetest.SQLite(filepath.Join(t.TempDir(), "tenant.db")).Connector
	}
	root := t.TempDir()
	db, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	id := database.TenantID(db)
	if id == "" {
		t.Fatal("empty installation")
	}
	ctx := tenant.Bind(t.Context(), tenant.Principal{TenantID: id, Subject: "member"})
	rows := []turnqueueschema.ChatReceipt{{SessionID: "chat", RequestID: "one", TurnID: "first"}, {SessionID: "chat", RequestID: "two", TurnID: "second"}}
	if err := db.WithContext(ctx).Create(&rows).Error; err != nil || rows[1].TenantID != id {
		t.Fatalf("scope batch %v", err)
	}
	foreign := rows[0]
	foreign.TenantID = "other"
	if err := db.Create(&foreign).Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("foreign insert: %v", err)
	}
	if err := db.Exec("INSERT INTO chat_receipts (tenant_id,session_id,request_id,turn_id,digest,steer_outcome) VALUES (?,?,?,?,?,?)", "other", "chat", "one", "hidden", "x", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatalf("scope leaked: %d %v", len(rows), err)
	}
	wrong := tenant.Bind(ctx, tenant.Principal{TenantID: "other", Subject: "member"})
	if err := database.NewHandle(db).For(wrong).Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("mismatched handle: %v", err)
	}
	if err := db.Model(&foreign).Update("digest", "overwritten").Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("foreign update: %v", err)
	}
	if res := db.Model(&rows[0]).Update("digest", "updated"); res.Error != nil || res.RowsAffected != 1 {
		t.Fatalf("update: %d %v", res.RowsAffected, res.Error)
	}
	if err := db.WithContext(wrong).Find(&rows).Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("foreign selection: %v", err)
	}
	if err := db.WithContext(wrong).Exec("SELECT 1").Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("unscoped SQL: %v", err)
	}
	if err := db.Delete(&turnqueueschema.ChatReceipt{}).Error; !errors.Is(err, gorm.ErrMissingWhereClause) {
		t.Fatalf("unqualified delete: %v", err)
	}
	if res := db.Where("request_id = ?", "one").Delete(&turnqueueschema.ChatReceipt{}); res.Error != nil || res.RowsAffected != 1 {
		t.Fatalf("unscoped delete: %v %d", res.Error, res.RowsAffected)
	}
	other := databasetest.TemporarySQLite(t)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return database.NewHandle(other).For(database.WithTx(ctx, tx)).Find(&rows).Error
	}); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("transaction crossover: %v", err)
	}
	cfg.TenantID = "other"
	if _, err := databasetest.OpenExisting(cfg); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("wrong database accepted: %v", err)
	}
	cfg.TenantID = id
	peer, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(peer) }()
	if err := peer.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].TurnID != "second" {
		t.Fatalf("peer: %d %v", len(rows), err)
	}
}
