package handlers

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/http/mount"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	identityfixtures "github.com/cocofhu/grasp/plugins/identity/accounts/fixtures"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	identityroutes "github.com/cocofhu/grasp/plugins/identity/routes"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func sshKeyLine(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := ssh.NewPublicKey(pub)
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " me@laptop"
}

func setupSSHKeyHandlers(t *testing.T) *Handlers {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "h.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(identityfixtures.SSHKeyTables()...); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	authtest.SeedAccount(t, db, "alice", "fixture-password", false)
	authtest.SeedAccount(t, db, "admin", "fixture-password", true)
	getCfg := func() *config.Config { return cfg }
	return &Handlers{SSHKeys: identity.NewSSHKeys(db), Auth: auth.NewHTTP(identity.NewAuth(db, getCfg).Ports)}
}

func sshKeyRouter(h *Handlers) *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if user := c.GetHeader("X-Test-User"); user != "" {
			c.Set("auth_session", &identityapi.Session{Username: user})
		}
	})
	identityroutes.Mount(mount.Groups{API: r.Group("/api")}, h)
	return r
}

func doJSON(r http.Handler, method, path, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSSHKeyHandlersCRUD(t *testing.T) {
	h := setupSSHKeyHandlers(t)
	r := sshKeyRouter(h)
	line := sshKeyLine(t)
	body, _ := json.Marshal(map[string]string{"publicKey": line})

	if w := doJSON(r, http.MethodPost, "/api/me/ssh-keys", "", string(body)); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous add = %d", w.Code)
	}
	w := doJSON(r, http.MethodPost, "/api/me/ssh-keys", "alice", string(body))
	if w.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", w.Code, w.Body)
	}
	var created identityapi.SSHKey
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.Name != "me@laptop" || !strings.HasPrefix(created.Fingerprint, "SHA256:") || strings.Contains(w.Body.String(), "alice") {
		t.Fatalf("created = %s", w.Body)
	}
	if w := doJSON(r, http.MethodPost, "/api/me/ssh-keys", "bob", string(body)); w.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d", w.Code)
	}
	if w := doJSON(r, http.MethodPost, "/api/me/ssh-keys", "alice", `{"publicKey":"nope"}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"ssh_key_invalid"`) {
		t.Fatalf("invalid = %d %s", w.Code, w.Body)
	}
	if w := doJSON(r, http.MethodPost, "/api/me/ssh-keys", "alice", `{`); w.Code != http.StatusBadRequest {
		t.Fatalf("bad json = %d", w.Code)
	}

	w = doJSON(r, http.MethodGet, "/api/me/ssh-keys", "alice", "")
	var list struct{ Keys []identityapi.SSHKey }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Keys) != 1 {
		t.Fatalf("list = %s", w.Body)
	}
	w = doJSON(r, http.MethodGet, "/api/me/ssh-keys", "bob", "")
	if !strings.Contains(w.Body.String(), `"keys":[]`) {
		t.Fatalf("other user's list = %s", w.Body)
	}

	id := strconv.FormatUint(uint64(created.ID), 10)
	if w := doJSON(r, http.MethodDelete, "/api/me/ssh-keys/"+id, "bob", ""); w.Code != http.StatusNotFound {
		t.Fatalf("cross-user delete = %d", w.Code)
	}
	if w := doJSON(r, http.MethodDelete, "/api/me/ssh-keys/x", "alice", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("bad id = %d", w.Code)
	}
	if w := doJSON(r, http.MethodDelete, "/api/me/ssh-keys/"+id, "alice", ""); w.Code != http.StatusOK {
		t.Fatalf("delete = %d", w.Code)
	}
	h.SSHKeys = nil
	r = sshKeyRouter(h)
	if w := doJSON(r, http.MethodGet, "/api/me/ssh-keys", "alice", ""); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"code":"ssh_keys_unavailable"`) {
		t.Fatalf("no service = %d", w.Code)
	}
}
