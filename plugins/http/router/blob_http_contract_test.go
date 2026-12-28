package router

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type blobReadFailureStore struct{ blob.Store }
type blobReadFailure struct{}

func (blobReadFailure) Read([]byte) (int, error) { return 0, errors.New("fixture read failure") }
func (blobReadFailure) Close() error             { return nil }

func (blobReadFailureStore) Open(context.Context, blob.Ref) (io.ReadCloser, blob.Meta, error) {
	return blobReadFailure{}, blob.Meta{Name: "voice.mp3", MimeType: "audio/mpeg"}, nil
}

func TestBlobHTTPContract(t *testing.T) {
	const password = "fixture-only-password"
	db := databasetest.TemporarySQLite(t)
	authtest.SeedAccount(t, db, "reader", password, false)
	cfg := &config.Config{Auth: config.AuthConfig{SessionTTL: "1h"}}
	getConfig := func() *config.Config { return cfg }
	bucketstore, err := databasetest.NewBucket(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	store := blob.New(bucketstore)
	ref, err := store.Put(t.Context(), strings.NewReader("0123456789ABCDEF"), blob.Meta{MimeType: "audio/mpeg", Name: "voice.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	audioPath := "/api/blobs/" + ref.ID()
	h := &handlers.Handlers{Auth: auth.NewHTTP(identity.NewAuth(db, getConfig).Ports), Blobs: store}
	start := func() *httptest.Server {
		srv := httptest.NewServer(RouteInputs{}.Router(h, nil))
		t.Cleanup(srv.Close)
		return srv
	}
	srv := start()
	reader := plugintest.LoginHTTPContract(t, srv, "reader", password)
	snapshot, _ := plugintest.BlobAndSSHContracts(t)
	record := func(name, method, path string, cookie *http.Cookie, headers map[string]string, status int) {
		t.Helper()
		snapshot.Record(srv, name, method, path, cookie, headers, status)
	}
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site"}
	recordBlobReadContracts(record, audioPath, reader, crossSite)
	srv.Close()
	h.Blobs = nil
	srv = start()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		record("blob_store_disabled", method, audioPath, reader, nil, http.StatusServiceUnavailable)
	}
	srv.Close()
	h.Blobs = blobReadFailureStore{Store: store}
	srv = start()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		record("blob_read_failed", method, audioPath, reader, nil, http.StatusInternalServerError)
	}
	snapshot.Assert()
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
