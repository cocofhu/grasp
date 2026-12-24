package agentcatalog_test

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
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
	if saved, err := profiles.Create(agent); err != nil || saved.Name != agent.Name {
		t.Fatalf("create profile: %q, %v", saved.Name, err)
	}
	duplicate := agent
	duplicate.Files = []agentapi.AgentFile{{Path: "rules.md", Content: "duplicate"}}
	if _, err := profiles.Create(duplicate); !errors.Is(err, profile.ErrAgentExists) {
		t.Fatalf("duplicate profile: %v", err)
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
	if _, err := profiles.ExportZIP("writer"); err == nil {
		t.Fatal("exported a stale profile")
	}
	if _, err := profiles.ExportInstallationAgentsZIP(); err == nil {
		t.Fatal("exported an incomplete installation")
	}
	if err := profiles.Delete("writer"); err == nil {
		t.Fatal("deleted profile with unreadable snapshot")
	}
}

func TestDefaultAgentRetryPreservesPublishedEdits(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	agents, _, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agents.Close(t.Context()) }()
	seed := func() agentapi.Agent {
		return agentapi.Agent{Name: profile.DefaultAgentName, AcpBackend: clicatalog.BackendCursor,
			Files: []agentapi.AgentFile{{Path: "instructions.md", Content: "template\n"}}}
	}
	if err := agents.EnsureDefaultAgent(seed); err != nil {
		t.Fatal(err)
	}
	edited := seed()
	edited.Files[0].Content = "customized\n"
	if _, err := agents.SaveAgentWithVcs(edited, "editor", "customize", true); err != nil {
		t.Fatal(err)
	}

	peer, _, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peer.Close(t.Context()) }()
	if err := peer.EnsureDefaultAgent(func() agentapi.Agent {
		t.Error("bootstrap requested a replacement for the saved Assistant")
		return seed()
	}); err != nil {
		t.Fatal(err)
	}
	got, ok := peer.Get(edited.Name)
	if !ok || len(got.Files) != 1 || got.Files[0].Content != edited.Files[0].Content {
		t.Fatalf("saved profile after retry: %+v", got)
	}
	history, err := peer.ListRevisions(edited.Name, 10)
	if err != nil || len(history) < 2 {
		t.Fatalf("history after retry: %+v %v", history, err)
	}
	diff, err := peer.DiffRevision(edited.Name, history[0].SHA)
	if err != nil || !strings.Contains(diff, "-template") || !strings.Contains(diff, "+customized") {
		t.Fatalf("saved revision after retry: %q %v", diff, err)
	}
}
