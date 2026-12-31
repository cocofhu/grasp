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
	cfg.Database = databasetest.SQLite(filepath.Join(t.TempDir(), "db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	if endpoint := os.Getenv("GRASP_TEST_S3"); endpoint != "" {
		cfg.Storage.S3 = databasetest.S3Config(endpoint)
	}
	open := func() (*agentcatalog.Service, func()) {
		svc, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
		if err != nil {
			t.Fatal(err)
		}
		agents, err := agentcatalog.Open(svc.DB, agentcatalog.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return agents, func() {
			if err := errors.Join(agents.Close(t.Context()), svc.Close(t.Context())); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, closeA := open()
	agent := agentapi.Agent{Name: "writer", AcpBackend: clicatalog.BackendCursor, Files: []agentapi.AgentFile{{Path: "rules/writer.md", Content: "initial"}}}
	if err := a.Save(agent); err != nil {
		t.Fatal(err)
	}
	b, closeB := open()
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
	history, err := b.ListRevisions("writer", 10)
	if err != nil || len(history) < 2 {
		t.Fatalf("history %+v %v", history, err)
	}
	closeB()
	c, closeC := open()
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

// A writer may disappear after replacing only the workspace, or after
// completing the checkout but before publishing the SQL head.
func TestIncompleteEditsNeverReachCatalogReaders(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	agents, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agents.Close(t.Context()) }()
	saved := agentapi.Agent{Name: "editor", AcpBackend: clicatalog.BackendCodex, Env: map[string]string{"MARK": "old"}, Files: []agentapi.AgentFile{{Path: "instructions.md", Content: "old"}}}
	if err := agents.Save(saved); err != nil {
		t.Fatal(err)
	}
	writer, err := store.New(db, "profiles")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	stopped := errors.New("interrupted edit")
	for _, complete := range []bool{false, true} {
		err := writer.Edit(func(dir string) error {
			if err := os.WriteFile(filepath.Join(dir, "editor", "workspace", "instructions.md"), []byte("new"), 0600); err != nil {
				return err
			}
			if complete {
				if err := os.WriteFile(filepath.Join(dir, "editor", "agent.json"), []byte(`{"env":{"MARK":"new"}}`), 0600); err != nil {
					return err
				}
			}
			checkCatalogRevision(t, agents)
			return stopped
		})
		if !errors.Is(err, stopped) {
			t.Fatal(err)
		}
		peer, err := agentcatalog.Open(db, agentcatalog.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkCatalogRevision(t, peer)
		if err := peer.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func checkCatalogRevision(t *testing.T, agents *agentcatalog.Service) {
	t.Helper()
	a, ok, err := agents.Lookup("editor")
	if err != nil || !ok || len(a.Files) != 1 || a.Env["MARK"] != "old" || a.Files[0].Content != "old" {
		t.Fatalf("partially published agent: %+v %v", a, err)
	}
}

func TestCatalogCloseDrainsProfileRead(t *testing.T) {
	v, err := store.New(databasetest.TemporarySQLite(t), "profiles")
	if err != nil {
		t.Fatal(err)
	}
	root, err := v.View()
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	_, _, err = v.ReadProfile("editor", func(path string) (agentapi.Agent, bool, error) {
		go func() {
			close(started)
			done <- v.Close()
		}()
		<-started
		if _, err := os.Stat(path); err != nil {
			return agentapi.Agent{}, false, err
		}
		return agentapi.Agent{}, false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("scratch tree retained after shutdown")
	}
	if _, err := v.View(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("late view: %v", err)
	}
	if _, _, err := v.ReadProfile("editor", nil); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("late read: %v", err)
	}
	if err := v.Edit(nil); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("late edit: %v", err)
	}
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
}
