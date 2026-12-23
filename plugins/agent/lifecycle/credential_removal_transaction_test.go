package lifecycle_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestCredentialRemovalRollsBackConnections(t *testing.T) {
	credentialtest.SetKey(t)
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			checkCredentialRemovalRollback(t, fixture.driver, fixture.dsn)
		})
	}
}

func checkCredentialRemovalRollback(t *testing.T, driver config.DatabaseDriver, dsn func(*testing.T) string) {
	root := t.TempDir()
	cfg := config.DatabaseConfig{Driver: driver, Path: filepath.Join(root, "credential.db")}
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

	credentials := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	connections := modelcatalog.NewConnections(db)
	key := credentialtest.CreateModelKey(t, credentials, "Transactional model key")
	connection, err := connections.Create(modelconfigtest.CredentialConnection(key.ID))
	if err != nil {
		t.Fatal(err)
	}

	var notified []string
	credentials.SetCodexLoginHooks(credentialRemovalHook{gone: func(id string) {
		notified = append(notified, id)
		if _, err := credentials.Get(key.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
			t.Errorf("credential visible to the notification after deletion: %v", err)
		}
		if _, err := connections.Get(connection.ID); !errors.Is(err, modelconfigapi.ErrModelConnectionNotFound) {
			t.Errorf("connection visible to the notification after deletion: %v", err)
		}
	}})

	failDelete := true
	injectedErr := errors.New("credential delete failed")
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:credential_delete", func(tx *gorm.DB) {
		if _, deletingCredential := tx.Statement.Dest.(*credentialtest.Record); !deletingCredential {
			return
		}
		var remaining int64
		err := tx.Session(&gorm.Session{NewDB: true}).Model(&modelconfigtest.Connection{}).
			Where("credential_id = ?", key.ID).Count(&remaining).Error
		if err != nil || remaining != 0 {
			t.Errorf("credential delete began before its connections were deleted in the same transaction: remaining %d, err %v", remaining, err)
		}
		if failDelete {
			_ = tx.AddError(injectedErr)
		}
	}); err != nil {
		t.Fatal(err)
	}

	if err := credentials.Remove(" " + key.ID + " "); !errors.Is(err, injectedErr) {
		t.Fatalf("remove error = %v, want %v", err, injectedErr)
	}
	if _, err := credentials.Get(key.ID); err != nil {
		t.Fatalf("credential was lost on rollback: %v", err)
	}
	if _, err := connections.Get(connection.ID); err != nil {
		t.Fatalf("connection was lost on rollback: %v", err)
	}
	if len(notified) != 0 {
		t.Fatalf("rollback notified Codex about %v", notified)
	}

	failDelete = false
	if err := credentials.Remove(key.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(notified, []string{key.ID}) {
		t.Fatalf("committed removal notified Codex about %v, want %s", notified, key.ID)
	}
}

type credentialRemovalHook struct{ gone func(string) }

func (h credentialRemovalHook) CodexLoginSaved(string)                              {}
func (h credentialRemovalHook) CodexLoginGone(id string)                            { h.gone(id) }
func (h credentialRemovalHook) CodexLoginInfo(string) *credentialapi.CodexLoginInfo { return nil }
