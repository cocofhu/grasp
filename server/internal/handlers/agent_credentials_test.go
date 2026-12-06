package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/auth"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

func TestAgentCredentialHTTPPersonalScope(t *testing.T) {
	setSecretsKey(t)
	gin.SetMode(gin.TestMode)
	db, err := database.OpenSQLiteTest(t.TempDir() + "/c.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	h := &handlers.Handlers{Credentials: services.NewCredentialService(db), Auth: auth.NewService(db, nil)}
	r := gin.New()
	as := func(next gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) {
			if user := c.GetHeader("X-Test-User"); user != "" {
				c.Set("auth_session", &models.Session{Username: user})
			}
			next(c)
		}
	}
	r.GET("/api/workspace/credentials", as(h.ListCredentials))
	r.POST("/api/workspace/credentials", as(h.CreateCredential))
	r.PATCH("/api/workspace/credentials/:credentialId", as(h.UpdateCredential))
	r.POST("/api/workspace/credentials/:credentialId/revoke", as(h.RevokeCredential))
	r.DELETE("/api/workspace/credentials/:credentialId", as(h.ClearCredential))
	r.DELETE("/api/workspace/credentials/:credentialId/account", as(h.RemoveCredential))
	r.GET("/api/workspace/credentials/:credentialId/uses", as(h.ListCredentialUses))
	do := func(user, method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	login := map[string]any{"purpose": "agent", "secretKind": "login", "name": "Mailbox", "scope": "personal",
		"fields": map[string]string{"url": "https://mail.example.com", "username": "alice"}, "secrets": map[string]string{"password": "alice-mail-pass"}}
	w := do("alice", http.MethodPost, "/api/workspace/credentials", login)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "alice-mail-pass") {
		t.Fatalf("create = %d %s", w.Code, w.Body.String())
	}
	var created services.CredentialView
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.Scope != "personal" || strings.Contains(w.Body.String(), "ownerUserId") {
		t.Fatalf("created = %s", w.Body.String())
	}
	if w := do("", http.MethodPost, "/api/workspace/credentials", login); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"field":"scope"`) {
		t.Fatalf("anonymous personal = %d %s", w.Code, w.Body.String())
	}
	bad := map[string]any{"purpose": "agent", "secretKind": "file", "name": "Env", "fields": map[string]string{"path": "/etc/x"}, "secrets": map[string]string{"content": "x"}}
	if w := do("alice", http.MethodPost, "/api/workspace/credentials", bad); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"agent_credential_invalid"`) || !strings.Contains(w.Body.String(), `"field":"path"`) {
		t.Fatalf("bad path = %d %s", w.Code, w.Body.String())
	}

	if w := do("bob", http.MethodGet, "/api/workspace/credentials", nil); strings.Contains(w.Body.String(), created.ID) {
		t.Fatalf("bob lists alice's credential: %s", w.Body.String())
	}
	if w := do("alice", http.MethodGet, "/api/workspace/credentials", nil); !strings.Contains(w.Body.String(), created.ID) {
		t.Fatalf("alice misses her credential: %s", w.Body.String())
	}
	for _, req := range []struct{ method, path string }{
		{http.MethodPatch, "/api/workspace/credentials/" + created.ID},
		{http.MethodPost, "/api/workspace/credentials/" + created.ID + "/revoke"},
		{http.MethodDelete, "/api/workspace/credentials/" + created.ID},
		{http.MethodDelete, "/api/workspace/credentials/" + created.ID + "/account"},
		{http.MethodGet, "/api/workspace/credentials/" + created.ID + "/uses"},
	} {
		if w := do("bob", req.method, req.path, map[string]any{"name": "taken"}); w.Code != http.StatusNotFound {
			t.Fatalf("bob %s %s = %d %s", req.method, req.path, w.Code, w.Body.String())
		}
	}
	if w := do("alice", http.MethodGet, "/api/workspace/credentials/"+created.ID+"/uses", nil); w.Code != http.StatusOK || w.Body.String() != `{"items":[]}` {
		t.Fatalf("uses = %d %s", w.Code, w.Body.String())
	}
	if w := do("alice", http.MethodPatch, "/api/workspace/credentials/"+created.ID, map[string]any{"note": "work only"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"note":"work only"`) {
		t.Fatalf("update = %d %s", w.Code, w.Body.String())
	}
	if w := do("alice", http.MethodDelete, "/api/workspace/credentials/"+created.ID+"/account", nil); w.Code != http.StatusOK {
		t.Fatalf("remove = %d %s", w.Code, w.Body.String())
	}
}
