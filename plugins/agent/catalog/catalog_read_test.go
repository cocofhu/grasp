package agentcatalog_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcatalog "github.com/cocofhu/grasp/plugins/agent/catalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
	"github.com/cocofhu/grasp/plugins/agent/catalog/schema"
)

func TestCatalogReadErrors(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	agents, shared, err := agentcatalog.Open(db, agentcatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agents.Close(t.Context()) }()
	writeError := func(c *gin.Context, err error) {
		var failure *apperr.Error
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		c.AbortWithStatus(failure.Status)
	}
	h := httpapi.Handlers{Catalog: agents, Transport: httpapi.Transport{WriteError: writeError}}
	router := gin.New()
	router.GET("/agents", h.ListAgents)
	router.GET("/agents/:name", h.GetAgent)
	router.GET("/agents/:name/revisions", h.ListAgentWorkspaceRevisions)
	get := func(path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s status = %d, want %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	if data := get("/agents", http.StatusOK); data != "[]" {
		t.Fatalf("empty catalog: %q", data)
	}
	get("/agents/absent", http.StatusNotFound)
	if err := agents.Save(agentapi.Agent{Name: "editor", AcpBackend: clicatalog.BackendCodex}); err != nil {
		t.Fatal(err)
	}
	get("/agents/editor", http.StatusOK)
	if err := db.Migrator().DropTable(&schema.CatalogHead{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/agents", "/agents/editor", "/agents/editor/revisions"} {
		get(path, http.StatusServiceUnavailable)
	}
	if _, err := shared.Load(); err == nil {
		t.Fatal("missing catalog head returned empty shared settings")
	}
}

func TestUnreadableProfilesAreNotPartialResults(t *testing.T) {
	for _, failure := range []string{"json", "workspace", "file"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			agents := agentcatalogtest.New(root)
			for _, name := range []string{"good", "other"} {
				if err := agents.Save(agentapi.Agent{Name: name, AcpBackend: clicatalog.BackendCodex}); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(root, "other")
			workspace := filepath.Join(dir, "workspace")
			var err error
			switch failure {
			case "json":
				err = os.WriteFile(filepath.Join(dir, "agent.json"), []byte("{"), 0600)
			case "workspace":
				if err = os.Remove(workspace); err == nil {
					err = os.WriteFile(workspace, nil, 0600)
				}
			case "file":
				err = os.Symlink("missing", filepath.Join(workspace, "broken"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if rows, err := agents.List(); err == nil || rows != nil {
				t.Fatalf("partial catalog: %v %v", rows, err)
			}
			if _, ok, err := agents.Lookup("other"); err == nil || ok {
				t.Fatalf("partial definition: %v %v", ok, err)
			}
			if _, err := agents.ExportInstallationAgentsZIP(); err == nil {
				t.Fatal("partial export")
			}
		})
	}
}
