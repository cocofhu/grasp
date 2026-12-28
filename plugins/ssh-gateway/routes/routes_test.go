package routes_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/mount"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/ssh-gateway/api"
	"github.com/cocofhu/grasp/plugins/ssh-gateway/routes"
)

const (
	gatewayPath = "/api/ssh-gateway"
	password    = "fixture-only-password"
)

type gatewayState struct{ info *api.Info }

func (g *gatewayState) Info() *api.Info { return g.info }

func gatewayHandlers(t *testing.T) *handlers.Handlers {
	t.Helper()
	db := databasetest.TemporarySQLite(t)
	authtest.SeedAccount(t, db, "reader", password, false)
	authtest.SeedAccount(t, db, "admin", password, true)
	cfg := &config.Config{Auth: config.AuthConfig{SessionTTL: "1h"}}
	getConfig := func() *config.Config { return cfg }
	return &handlers.Handlers{Auth: auth.NewHTTP(identity.NewAuth(db, getConfig).Ports), SSHKeys: identity.NewSSHKeys(db)}
}

func addAdminKey(t *testing.T, h *handlers.Handlers) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SSHKeys.Add(t.Context(), "admin", "fixture", strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))); err != nil {
		t.Fatal(err)
	}
}

func TestSSHGatewayInfoHandler(t *testing.T) {
	h := gatewayHandlers(t)
	gateway := &gatewayState{}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if user := c.GetHeader("X-Test-User"); user != "" {
			c.Set("auth_session", &identityapi.Session{Username: user})
		}
	})
	routes.Mount(mount.Groups{API: r.Group("/api")}, h, routes.Inputs{Gateway: gateway})
	get := func(user string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, gatewayPath, nil)
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%q: status %d, want %d: %s", user, w.Code, want, w.Body)
		}
		return w.Body.Bytes()
	}
	if body := get("reader", http.StatusOK); string(body) != `{"enabled":false}` {
		t.Fatalf("disabled = %s", body)
	}
	get("", http.StatusUnauthorized)
	gateway.info = &api.Info{PublicHost: "ssh.example.com", PublicPort: 2222, HostKeyFingerprint: "SHA256:host", AdminsOnly: true}
	var got struct {
		Enabled, AdminsOnly, Allowed, HasKey bool
		Host, HostKeyFingerprint             string
		Port                                 int
	}
	body := get("reader", http.StatusOK)
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Host != "ssh.example.com" || got.Port != 2222 || got.HostKeyFingerprint != "SHA256:host" ||
		!got.AdminsOnly || got.Allowed || got.HasKey {
		t.Fatalf("regular user = %s", body)
	}
	addAdminKey(t, h)
	body = get("admin", http.StatusOK)
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Allowed || !got.HasKey {
		t.Fatalf("admin = %s", body)
	}
}

func TestSSHGatewayHTTPContract(t *testing.T) {
	h := gatewayHandlers(t)
	addAdminKey(t, h)
	gateway := &gatewayState{}
	start := func() *httptest.Server {
		r := gin.New()
		group := r.Group("/api", h.Auth.APIMiddleware())
		auth.RegisterAccounts(group, h.Auth)
		routes.Mount(mount.Groups{API: group}, h, routes.Inputs{Gateway: gateway})
		srv := httptest.NewServer(r)
		t.Cleanup(srv.Close)
		return srv
	}
	srv := start()
	reader := plugintest.LoginHTTPContract(t, srv, "reader", password)
	admin := plugintest.LoginHTTPContract(t, srv, "admin", password)
	_, snapshot := plugintest.BlobAndSSHContracts(t)
	record := func(name string, cookie *http.Cookie, headers map[string]string, status int) {
		t.Helper()
		snapshot.Record(srv, name, http.MethodGet, gatewayPath, cookie, headers, status)
	}
	record("ssh_anonymous", nil, nil, http.StatusUnauthorized)
	record("ssh_cross_origin", reader, map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden)
	record("ssh_disabled", reader, nil, http.StatusOK)
	srv.Close()

	gateway.info = &api.Info{PublicHost: "ssh.example.test", PublicPort: 2222, HostKeyFingerprint: "SHA256:fixture", AdminsOnly: true}
	srv = start()
	record("ssh_enabled_regular", reader, nil, http.StatusOK)
	record("ssh_enabled_admin", admin, nil, http.StatusOK)
	srv.Close()

	gateway.info.AdminsOnly = false
	h.SSHKeys = nil
	srv = start()
	record("ssh_enabled_open_key_service_absent", reader, nil, http.StatusOK)
	snapshot.Assert()
}
