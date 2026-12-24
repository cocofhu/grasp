package agentcatalog_test

import (
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

// A broken head must not expose the last cached checkout as the current one
// or let a writer replace the catalog from an empty working directory.
func TestCatalogRecoversAfterUnreadableSnapshot(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	profiles, shared, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = profiles.Close(t.Context()) }()
	agent := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCodex, Files: []agentapi.AgentFile{{Path: "rules.md", Content: "initial"}}}
	if err := profiles.Save(agent); err != nil {
		t.Fatal(err)
	}
	if err := shared.Save(agentapi.SharedAgentConfig{Files: agent.Files}); err != nil {
		t.Fatal(err)
	}
	if profiles.WorkDir(agent.Name) == "" || shared.WorkDir() == "" || shared.Root() == "" {
		t.Fatal("missing initial checkout")
	}

	files, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	truncated, _, err := files.Put(t.Context(), strings.NewReader("truncated archive"), filestore.Binary)
	if err != nil {
		t.Fatal(err)
	}
	repair := replaceCatalogSnapshot(t, db, "profiles", truncated)
	checkUnavailableProfiles(t, profiles)
	if _, err := shared.Load(); err != nil {
		t.Fatalf("shared read: %v", err)
	}
	repair()
	if a, ok, err := profiles.Lookup(agent.Name); err != nil || !ok || len(a.Files) != 1 || a.Files[0].Content != "initial" {
		t.Fatalf("repaired profile: %+v, %v", a, err)
	}

	repair = replaceCatalogSnapshot(t, db, "shared", "missing-object")
	if _, err := shared.Load(); err == nil {
		t.Fatal("missing shared snapshot accepted")
	}
	if shared.Root() != "" || shared.WorkDir() != "" {
		t.Fatal("stale shared workspace")
	}
	if err := shared.Save(agentapi.SharedAgentConfig{}); err == nil {
		t.Fatal("overwrote missing shared snapshot")
	}
	if _, ok, err := profiles.Lookup(agent.Name); err != nil || !ok {
		t.Fatalf("profile read: %v", err)
	}
	repair()
	if cfg, err := shared.Load(); err != nil || len(cfg.Files) != 1 || cfg.Files[0].Content != "initial" {
		t.Fatalf("repaired defaults: %+v, %v", cfg, err)
	}
}

func replaceCatalogSnapshot(t *testing.T, db *gorm.DB, name, ref string) func() {
	t.Helper()
	var head schema.CatalogHead
	if err := db.Where("name = ?", name).Take(&head).Error; err != nil {
		t.Fatal(err)
	}
	publish := func(revision int64, payload string) {
		t.Helper()
		res := db.Model(&schema.CatalogHead{}).Where("name = ? AND revision = ?", name, revision-1).Updates(map[string]any{"revision": revision, "payload": payload})
		if res.Error != nil || res.RowsAffected != 1 {
			t.Fatalf("unexpected head change for %s: %v", name, res.Error)
		}
	}
	publish(head.Revision+1, ref)
	if peer, _, err := agentcatalog.Open(db, agentcatalog.Options{}); err == nil {
		_ = peer.Close(t.Context())
		t.Fatalf("opened a new controller with a broken %s snapshot", name)
	}
	return func() { publish(head.Revision+2, head.Payload) }
}

func checkUnavailableProfiles(t *testing.T, profiles *agentcatalog.Service) {
	t.Helper()
	if rows, err := profiles.List(); err == nil || rows != nil {
		t.Fatalf("stale profiles: %v, %v", rows, err)
	}
	if _, ok, err := profiles.Lookup("writer"); err == nil || ok {
		t.Fatalf("stale profile: %t, %v", ok, err)
	}
	if profiles.Root() != "" || profiles.WorkDir("writer") != "" || profiles.Exists("writer") {
		t.Fatal("stale checkout after publication")
	}
	if _, err := profiles.DiffRevision("writer", "old"); err == nil {
		t.Fatal("read stale history")
	}
	if err := profiles.Delete("writer"); err == nil {
		t.Fatal("deleted profile with unreadable snapshot")
	}
}
