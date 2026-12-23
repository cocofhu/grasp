package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type unavailableAudit struct{}

func (unavailableAudit) Append(context.Context, auditapi.Record) error {
	return errors.New("audit unavailable")
}

func TestOfflineKeyRotation(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Database.Driver = driver
			switch driver {
			case config.DatabaseDriverMySQL:
				cfg.Database.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.Database.DSN = databasetest.PostgresDSN(t)
			default:
				cfg.Database.Path = filepath.Join(t.TempDir(), "rotate.db")
			}
			db, err := serverschema.New().OpenWithFiles(cfg.Database, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			cfg.Database.TenantID = database.TenantID(db)
			verifyRotation(t, cfg, db)
		})
	}
}

func verifyRotation(t *testing.T, cfg *config.Config, db *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	credentialtest.SetKey(t)
	next := os.Getenv(crypto.SecretsKeyEnv)
	t.Setenv("GRASP_NEXT_SECRETS_KEY", next)
	credentialtest.SetKey(t)
	current := os.Getenv(crypto.SecretsKeyEnv)
	cfg.Security.SecretsKey = current
	configureKeySource(cfg)
	t.Cleanup(func() { crypto.SetKeySource(func() string { return os.Getenv(crypto.SecretsKeyEnv) }) })
	s := credential.New(db, nil)
	if err := s.BindSecretsKey(ctx); err != nil {
		t.Fatal(err)
	}
	encrypted, err := crypto.Encrypt("synthetic credential")
	if err != nil {
		t.Fatal(err)
	}
	rows := []credentialtest.Record{
		{ID: "a", ValueEnc: encrypted, SecretRevision: 9, Enabled: true},
		{ID: "b", ValueEnc: "bad", SecretRevision: 7},
		{ID: "c"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	assertUnchanged := func() {
		t.Helper()
		var a credentialtest.Record
		if err := db.Take(&a, "id = ?", "a").Error; err != nil || a.ValueEnc != encrypted {
			t.Fatalf("partial rotation %v", err)
		}
		if err := s.BindSecretsKey(ctx); err != nil {
			t.Fatal("partial key marker replacement", err)
		}
	}
	if err := rotateSecrets(ctx, cfg); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatalf("damaged row %v", err)
	}
	assertUnchanged()
	if err := db.Model(&rows[1]).UpdateColumn("value_enc", encrypted).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.RotateSecretsKey(ctx, current, next, unavailableAudit{}); err == nil {
		t.Fatal("rotated without audit")
	}
	assertUnchanged()
	if err := rotateSecrets(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := s.BindSecretsKey(ctx); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatal("old key still accepted")
	}
	if err := rotateSecrets(ctx, cfg); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatal("repeated rotation accepted")
	}
	cfg.Security.SecretsKey = next
	if err := s.BindSecretsKey(ctx); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatal("live config mutated the running key")
	}
	configureKeySource(cfg)
	if err := s.BindSecretsKey(ctx); err != nil {
		t.Fatal(err)
	}
	verifyRotatedRows(t, db)
}

func verifyRotatedRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	var saved []credentialtest.Record
	if err := db.Order("id").Find(&saved).Error; err != nil || len(saved) != 3 {
		t.Fatalf("missing credentials %v", err)
	}
	if saved[0].SecretRevision != 9 || saved[1].SecretRevision != 7 || saved[1].Enabled || saved[2].ValueEnc != "" {
		t.Fatal("rotation changed credential state")
	}
	for _, row := range saved[:2] {
		plain, err := crypto.Decrypt(row.ValueEnc)
		if err != nil || plain != "synthetic credential" {
			t.Fatalf("reopen failed %v", err)
		}
	}
	events, err := audit.New(db).ListAllMatching(auditapi.Filter{}, 10)
	if err != nil || len(events) != 1 || events[0].Action != "credentials.rotate_key" || events[0].ResourceID != database.TenantID(db) || len(events[0].Payload) > 0 || events[0].Summary != "Re-encrypted 2 credentials" {
		t.Fatalf("unexpected rotation audit %v", err)
	}
}
