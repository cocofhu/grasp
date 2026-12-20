package main

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	artifactschema "github.com/cocofhu/grasp/internal/artifact/schema"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/filestore"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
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
	if err := db.AutoMigrate(&sandboxschema.Sandbox{}, &conversationschema.Conversation{}, &conversationschema.ConversationMessage{}, &artifactschema.Artifact{}, &artifactschema.ArtifactVersion{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
