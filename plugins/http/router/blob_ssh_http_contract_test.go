package router

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type gatewayState struct{ info *sshaccess.Info }

func (g gatewayState) Info() *sshaccess.Info { return g.info }

type blobReadFailureStore struct{ blob.Store }
type blobReadFailure struct{}

func (blobReadFailure) Read([]byte) (int, error) { return 0, errors.New("fixture read failure") }
func (blobReadFailure) Close() error             { return nil }

func (blobReadFailureStore) Open(context.Context, blob.Ref) (io.ReadCloser, blob.Meta, error) {
	return blobReadFailure{}, blob.Meta{Name: "voice.mp3", MimeType: "audio/mpeg"}, nil
}

func TestBlobAndSSHGatewayHTTPContract(t *testing.T) {
	const sshPath = "/api/ssh-gateway"
	const password = "fixture-only-password"

	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "reader", password, false)
	authtest.SeedAccount(t, db, "admin", password, true)
	cfg := &config.Config{Auth: config.AuthConfig{SessionTTL: "1h"}}
	getConfig := func() *config.Config { return cfg }
	keys := identity.NewSSHKeys(db)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Add(t.Context(), "admin", "fixture", strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))); err != nil {
		t.Fatal(err)
	}
	bucketstore, err := databasetest.NewBucket(t.TempDir(), 0)
	store := blob.New(bucketstore)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(t.Context(), strings.NewReader("0123456789ABCDEF"), blob.Meta{MimeType: "audio/mpeg", Name: "voice.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	audioPath := "/api/blobs/" + ref.ID()
	h := &handlers.Handlers{Auth: auth.NewHTTP(identity.NewAuth(db, getConfig).Ports), Blobs: store, SSHKeys: keys}
	start := func() *httptest.Server {
		srv := httptest.NewServer(RouteInputs{}.Router(h, nil))
		t.Cleanup(srv.Close)
		return srv
	}
	srv := start()
	login := func(username string) *http.Cookie {
		t.Helper()
		body := strings.NewReader(`{"username":"` + username + `","password":"` + password + `"}`)
		resp, err := srv.Client().Post(srv.URL+"/api/auth/login", "application/json", body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fixture login: %d", resp.StatusCode)
		}
		for _, cookie := range resp.Cookies() {
			if cookie.Name == auth.CookieName {
				return cookie
			}
		}
		t.Fatal("fixture login did not return a session")
		return nil
	}
	reader := login("reader")
	admin := login("admin")
	snapshot := newHTTPContractSnapshot(t, "blob_ssh_http_contract.json")
	record := func(name, method, path string, cookie *http.Cookie, headers map[string]string, status int) {
		t.Helper()
		snapshot.record(srv, name, method, path, cookie, headers, status)
	}
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site"}
	record("ssh_anonymous", http.MethodGet, sshPath, nil, nil, http.StatusUnauthorized)
	record("ssh_cross_origin", http.MethodGet, sshPath, reader, crossSite, http.StatusForbidden)
	record("ssh_disabled", http.MethodGet, sshPath, reader, nil, http.StatusOK)

	recordBlobReadContracts(record, audioPath, reader, crossSite)
	srv.Close()
	info := &sshaccess.Info{
		PublicHost: "ssh.example.test", PublicPort: 2222, HostKeyFingerprint: "SHA256:fixture", AdminsOnly: true,
	}
	h.SSHGateway = gatewayState{info}
	h.Blobs = nil
	srv = start()
	record("ssh_enabled_regular", http.MethodGet, sshPath, reader, nil, http.StatusOK)
	record("ssh_enabled_admin", http.MethodGet, sshPath, admin, nil, http.StatusOK)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		record("blob_store_disabled", method, audioPath, reader, nil, http.StatusServiceUnavailable)
	}
	srv.Close()
	info.AdminsOnly = false
	h.SSHKeys = nil
	h.Blobs = blobReadFailureStore{Store: store}
	srv = start()
	record("ssh_enabled_open_key_service_absent", http.MethodGet, sshPath, reader, nil, http.StatusOK)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		record("blob_read_failed", method, audioPath, reader, nil, http.StatusInternalServerError)
	}
	snapshot.assert()
}

func recordBlobReadContracts(record func(name, method, path string, cookie *http.Cookie, headers map[string]string, status int), audioPath string, reader *http.Cookie, crossSite map[string]string) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		record("blob_anonymous", method, audioPath, nil, nil, http.StatusUnauthorized)
		record("blob_cross_origin", method, audioPath, reader, crossSite, http.StatusForbidden)
		record("blob_invalid", method, "/api/blobs/bad.id", reader, nil, http.StatusBadRequest)
		record("blob_missing", method, "/api/blobs/noSuchFixtureBlob", reader, nil, http.StatusNotFound)
		record("blob_full", method, audioPath, reader, nil, http.StatusOK)
		record("blob_range", method, audioPath, reader, map[string]string{"Range": "bytes=2-5"}, http.StatusPartialContent)
		record("blob_multi_range", method, audioPath, reader, map[string]string{"Range": "bytes=0-1,6-7"}, http.StatusPartialContent)
		record("blob_range_outside", method, audioPath, reader, map[string]string{"Range": "bytes=112-"}, http.StatusRequestedRangeNotSatisfiable)
		record("blob_range_malformed", method, audioPath, reader, map[string]string{"Range": "bytes=bad"}, http.StatusRequestedRangeNotSatisfiable)
		record("blob_if_none_match_star", method, audioPath, reader, map[string]string{"If-None-Match": "*"}, http.StatusNotModified)
		record("blob_if_match_absent", method, audioPath, reader, map[string]string{"If-Match": `"absent"`}, http.StatusPreconditionFailed)
		record("blob_if_range_mismatch", method, audioPath, reader, map[string]string{"Range": "bytes=2-5", "If-Range": `"absent"`}, http.StatusOK)
	}
}
