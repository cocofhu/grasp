package main

import (
	"path/filepath"
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type persistenceAgents map[string]agentapi.Agent

func (a persistenceAgents) Get(name string) (agentapi.Agent, bool) {
	agent, ok := a[name]
	return agent, ok
}

func persistenceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "persistence.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Sandbox{}, &models.Conversation{}, &models.ConversationMessage{}, &models.Artifact{}, &models.ArtifactVersion{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
