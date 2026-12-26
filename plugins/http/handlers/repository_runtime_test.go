package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	repositoryhttp "github.com/cocofhu/grasp/plugins/projects/repositories/httpapi"
)

func TestRepositoryHTTPAcceptsOnlyCatalogFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "repositories.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	h := &Handlers{Conversation: sessionapp.Open(sessiontest.Stores(db, nil), nil, nil, nil)}
	catalog := repositoryhttp.Handlers{Transport: h.RepositoryTransport(), Repositories: repositories.New(db, nil, nil)}
	r := gin.New()
	r.POST("/api/repositories", catalog.CreateRepository)
	r.PUT("/api/repositories/:id", catalog.UpdateRepository)
	r.GET("/api/repositories/:id", catalog.GetRepository)

	body := `{
		"name":" app ",
		"description":"clone only",
		"repoUrl":"https://github.com/acme/app.git",
		"defaultBranch":"main",
		"repoDirName":"app"
	}`
	rejectRepositoryFields(t, r, http.MethodPost, "/api/repositories")
	created := doRepository(t, r, http.MethodPost, "/api/repositories", body)
	if created["name"] != "app" || created["repoUrl"] != "https://github.com/acme/app.git" || created["defaultBranch"] != "main" || created["repoDirName"] != "app" || created["description"] != "clone only" {
		t.Fatalf("create response lost clone fields: %#v", created)
	}
	assertNoRuntimeFields(t, created)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("missing id")
	}

	updated := doRepository(t, r, http.MethodPut, "/api/repositories/"+id, `{
		"name":"app",
		"repoUrl":"git@github.com:acme/app.git",
		"defaultBranch":"dev"
	}`)
	if updated["repoUrl"] != "git@github.com:acme/app.git" || updated["defaultBranch"] != "dev" {
		t.Fatalf("update did not keep clone fields: %#v", updated)
	}
	assertNoRuntimeFields(t, updated)
	rejectRepositoryFields(t, r, http.MethodPut, "/api/repositories/"+id)
	got := doRepository(t, r, http.MethodGet, "/api/repositories/"+id, "")
	repository, _ := got["repository"].(map[string]any)
	if repository["repoUrl"] != "git@github.com:acme/app.git" || repository["name"] != "app" {
		t.Fatalf("readback: %#v", got)
	}
	assertNoRuntimeFields(t, repository)

	if err := db.Migrator().DropTable("conversations"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/repositories/"+id, nil))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "activeSessions") {
		t.Fatalf("failed session lookup appeared successful: %d %s", w.Code, w.Body)
	}

	columns, err := db.Migrator().ColumnTypes("repositories")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range columns {
		switch column.Name() {
		case "git_credential_type", "git_credential_id", "ssh_hosts_credential_id", "env", "credential_bindings":
			t.Errorf("unexpected persisted column %s", column.Name())
		}
	}
}

func rejectRepositoryFields(t *testing.T, r http.Handler, method, path string) {
	t.Helper()
	for _, body := range []string{
		`{"name":"other","repoUrl":"https://example.com/app.git","gitCredentialId":"key"}`,
		`{"name":"other","repoUrl":"https://example.com/app.git","env":{"APP_ENV":"prod"}}`,
		`{"name":"other","repoUrl":"https://example.com/app.git","credentialBindings":{}}`,
		`{"name":"other","repoUrl":"https://example.com/app.git"} {}`,
		`null`,
	} {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"invalid_request_body"`) {
			t.Errorf("%s %s returned %d for %s: %s", method, path, w.Code, body, w.Body)
		}
	}
}

func doRepository(t *testing.T, r http.Handler, method, path, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertNoRuntimeFields(t *testing.T, row map[string]any) {
	t.Helper()
	for _, key := range []string{"gitCredentialType", "gitCredentialId", "sshHostsCredentialId", "env", "credentialBindings"} {
		if _, ok := row[key]; ok {
			t.Fatalf("response still has %s: %#v", key, row)
		}
	}
}
