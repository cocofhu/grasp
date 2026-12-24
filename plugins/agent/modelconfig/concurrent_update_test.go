package modelconfig_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
)

func TestConfigDeleteDuringUpdate(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	_, configs, _, _, cfg := lifecycletest.ModelConfigurationFixture(t, db)
	ready, proceed := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(proceed) })
	defer resume()
	var once sync.Once
	if err := db.Callback().Update().Before("gorm:begin_transaction").Register("test:pause", func(_ *gorm.DB) {
		once.Do(func() { close(ready); <-proceed })
	}); err != nil {
		t.Fatal(err)
	}
	cfg.Name = "delayed update"
	done := make(chan error, 1)
	go func() { _, err := configs.Update(cfg.ID, cfg); done <- err }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("early return %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no update")
	}
	if err := configs.Delete(cfg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := configs.Get(cfg.ID); err == nil {
		t.Fatal("delete did not commit")
	}
	resume()
	updateErr := <-done
	row, err := configs.Get(cfg.ID)
	if !errors.Is(err, modelconfigapi.ErrModelConfigurationNotFound) || !errors.Is(updateErr, modelconfigapi.ErrModelConfigurationNotFound) {
		t.Errorf("deleted configuration recreated: name=%q revision=%d, update error=%v", row.Name, row.Revision, updateErr)
	}
}

func TestConnectionUpdateRejectsStaleRevision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	connections, _, _, connection, _ := lifecycletest.ModelConfigurationFixture(t, db)
	// Commit a concurrent update after reading the revision, before locking the account.
	winner := connection
	winner.Name = "winner"
	advanced := false
	if err := db.Callback().Query().After("gorm:query").Register("test:advance", func(tx *gorm.DB) {
		if tx.Statement.Table != "model_connections" || advanced {
			return
		}
		advanced = true
		if _, err := connections.Update(winner.ID, winner); err != nil {
			_ = tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}

	connection.Name = "obsolete"
	if _, err := connections.Update(connection.ID, connection); !apperr.IsCode(err, apperr.RequestConflict) {
		t.Fatalf("stale update: %v", err)
	}
	got, err := connections.Get(connection.ID)
	if err != nil || got.Name != winner.Name || got.Revision != connection.Revision+1 {
		t.Fatalf("winner overwritten: %+v %v", got, err)
	}
}
