package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/repositories"
)

func TestRepositoryHTTPIgnoresLegacyRuntimeFields(t *testing.T) {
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
	h := &Handlers{Conversation: sessionapp.NewConversationService(db, nil, nil, repositories.New(db, nil, nil))}
	r := gin.New()
	r.POST("/api/repositories", h.CreateRepository)
	r.PUT("/api/repositories/:id", h.UpdateRepository)
	r.GET("/api/repositories/:id", h.GetRepository)

	body := `{
		"name":" app ",
		"description":"clone only",
		"repoUrl":"https://github.com/acme/app.git",
		"defaultBranch":"main",
		"repoDirName":"app",
		"gitCredentialType":"github_https",
		"gitCredentialId":"cred-1",
		"sshHostsCredentialId":"hosts-1",
		"env":{"APP_ENV":"dev","GITHUB_TOKEN":"nope"},
		"credentialBindings":{"NPM_TOKEN":"cred-2"}
	}`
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
		"defaultBranch":"dev",
		"gitCredentialType":"ssh",
		"gitCredentialId":"key",
		"env":{"APP_ENV":"prod"},
		"credentialBindings":{"API_TOKEN":"cred-3"}
	}`)
	if updated["repoUrl"] != "git@github.com:acme/app.git" || updated["defaultBranch"] != "dev" {
		t.Fatalf("update did not keep clone fields: %#v", updated)
	}
	assertNoRuntimeFields(t, updated)
	got := doRepository(t, r, http.MethodGet, "/api/repositories/"+id, "")
	repository, _ := got["repository"].(map[string]any)
	if repository["repoUrl"] != "git@github.com:acme/app.git" || repository["name"] != "app" {
		t.Fatalf("readback: %#v", got)
	}
	assertNoRuntimeFields(t, repository)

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
