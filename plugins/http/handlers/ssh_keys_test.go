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
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	gatewayapi "github.com/cocofhu/grasp/plugins/ssh-gateway/api"
	gatewayroutes "github.com/cocofhu/grasp/plugins/ssh-gateway/routes"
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

type gatewayState struct{ info *gatewayapi.Info }

func (g gatewayState) Info() *gatewayapi.Info { return g.info }

func setupSSHKeyHandlers(t *testing.T, gateway gatewayapi.Gateway) (*gin.Engine, *Handlers) {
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
	h := &Handlers{SSHKeys: identity.NewSSHKeys(db), Auth: auth.NewHTTP(identity.NewAuth(db, getCfg).Ports)}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if user := c.GetHeader("X-Test-User"); user != "" {
			c.Set("auth_session", &identityapi.Session{Username: user})
		}
	})
	gatewayroutes.Mount(mount.Groups{API: r.Group("/api")}, h, gatewayroutes.Inputs{Gateway: gateway})
	r.GET("/api/me/ssh-keys", h.ListSSHKeys)
	r.POST("/api/me/ssh-keys", h.AddSSHKey)
	r.DELETE("/api/me/ssh-keys/:id", h.DeleteSSHKey)
	return r, h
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
	r, _ := setupSSHKeyHandlers(t, nil)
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
}

func TestSSHGatewayInfoHandler(t *testing.T) {
	gateway := &gatewayState{}
	r, h := setupSSHKeyHandlers(t, gateway)
	if w := doJSON(r, http.MethodGet, "/api/ssh-gateway", "alice", ""); w.Body.String() != `{"enabled":false}` {
		t.Fatalf("disabled = %s", w.Body)
	}
	if w := doJSON(r, http.MethodGet, "/api/ssh-gateway", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d", w.Code)
	}

	gateway.info = &gatewayapi.Info{PublicHost: "ssh.example.com", PublicPort: 2222, HostKeyFingerprint: "SHA256:host", AdminsOnly: true}
	var got struct {
		Enabled, AdminsOnly, Allowed, HasKey bool
		Host, HostKeyFingerprint             string
		Port                                 int
	}
	w := doJSON(r, http.MethodGet, "/api/ssh-gateway", "alice", "")
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Enabled || got.Host != "ssh.example.com" || got.Port != 2222 || got.HostKeyFingerprint != "SHA256:host" ||
		!got.AdminsOnly || got.Allowed || got.HasKey {
		t.Fatalf("regular user = %s", w.Body)
	}
	if _, err := h.SSHKeys.Add(t.Context(), "admin", "", sshKeyLine(t)); err != nil {
		t.Fatal(err)
	}
	w = doJSON(r, http.MethodGet, "/api/ssh-gateway", "admin", "")
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Allowed || !got.HasKey {
		t.Fatalf("admin = %s", w.Body)
	}

	h.SSHKeys = nil
	if w := doJSON(r, http.MethodGet, "/api/me/ssh-keys", "alice", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no service = %d", w.Code)
	}
}
