package agentcatalog_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
	"github.com/cocofhu/grasp/plugins/storage"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestCatalogSurvivesControllerReplacement(t *testing.T) {
	cfg := &config.Config{}
	cfg.Database.Path = filepath.Join(t.TempDir(), "db")
	cfg.Storage.S3 = databasetest.S3Server(t)
	if endpoint := os.Getenv("GRASP_TEST_S3"); endpoint != "" {
		cfg.Storage.S3 = databasetest.S3Config(endpoint)
	}
	open := func() (*agentcatalog.Service, *agentcatalog.Shared, func()) {
		svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
		if err != nil {
			t.Fatal(err)
		}
		agents, shared, err := agentcatalog.Open(svc.DB, agentcatalog.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return agents, shared, func() {
			if err := errors.Join(agents.Close(t.Context()), svc.Close(t.Context())); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, common, closeA := open()
	agent := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCursor, Files: []agentapi.AgentFile{{Path: "rules/writer.md", Content: "initial"}}}
	if err := a.Save(agent); err != nil {
		t.Fatal(err)
	}
	b, shared, closeB := open()
	if err := common.Save(agentapi.SharedAgentConfig{Files: []agentapi.AgentFile{{Path: "rules/shared.md", Content: "shared"}}}); err != nil {
		t.Fatal(err)
	}
	agent.Files[0].Content = "updated"
	if _, err := a.SaveAgentWithVcs(agent, "editor", "revision", true); err != nil {
		t.Fatal(err)
	}
	dir := a.Root()
	closeA()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale checkout after shutdown")
	}
	if got, ok := b.Get("writer"); !ok || len(got.Files) != 1 || got.Files[0].Content != "updated" {
		t.Fatalf("profile %+v", got)
	}
	if got := shared.Get(); len(got.Files) != 1 || got.Files[0].Content != "shared" {
		t.Fatalf("shared %+v", got)
	}
	history, err := b.ListRevisions("writer", 10)
	if err != nil || len(history) < 2 {
		t.Fatalf("history %+v %v", history, err)
	}
	closeB()
	c, _, closeC := open()
	defer closeC()
	if _, err := c.RestoreWorkspaceVcs("writer", history[len(history)-1].SHA, "editor", "restore"); err != nil {
		t.Fatal(err)
	}
	if got, ok := c.Get("writer"); !ok || len(got.Files) != 1 || got.Files[0].Content != "initial" {
		t.Fatalf("restored %+v", got)
	}
}

func TestStaleCatalogCannotPublish(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	a, err := store.New(db, "profiles")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := store.New(db, "profiles")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	write := func(text string) func(string) error {
		return func(dir string) error { return os.WriteFile(filepath.Join(dir, "state"), []byte(text), 0600) }
	}
	for range 2 {
		err = a.Edit(func(root string) error {
			if err := b.Edit(write("winner")); err != nil {
				return err
			}
			return write("stale")(root)
		})
		if !errors.Is(err, store.ErrConflict) {
			t.Fatalf("stale edit: %v", err)
		}
	}
	root, err := a.View()
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "state")); err != nil || string(data) != "winner" {
		t.Fatalf("winner %s %v", data, err)
	}
}
