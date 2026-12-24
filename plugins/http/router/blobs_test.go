package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestBlobRangesRequireExistingLogin(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "admin", "attachment-test", false)
	cfg := &config.Config{Auth: config.AuthConfig{SessionTTL: "1h"}}
	store := blob.NewMemory()
	ref, err := store.Put(context.Background(), strings.NewReader("attachment"), blob.Meta{MimeType: "audio/mpeg", Name: "voice.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	r := RouteInputs{}.Router(&handlers.Handlers{Auth: auth.NewHTTP(identity.NewAuth(db, func() *config.Config { return cfg }).Ports), Blobs: store}, nil)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req := httptest.NewRequest(method, "/api/blobs/"+ref.ID(), nil)
		req.Header.Set("Range", "bytes=0-2")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous range: %d", w.Code)
		}
	}
	login := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"attachment-test"}`))
	login.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, login)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/blobs/"+ref.ID(), nil)
	for _, cookie := range w.Result().Cookies() {
		req.AddCookie(cookie)
	}
	req.Header.Set("Range", "bytes=0-2")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent || w.Body.String() != "att" {
		t.Fatalf("authenticated range: %d %s", w.Code, w.Body)
	}
}
