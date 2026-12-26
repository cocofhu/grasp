package databasetest

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// S3Config selects the isolated path-style bucket used by integration tests.
func S3Config(url string) config.S3Config {
	return config.S3Config{Bucket: "grasp-test", Endpoint: url, AccessKeyID: "test", SecretAccessKey: "test", PathStyle: true}
}

// S3Server implements the single-part S3 operations used by controller tests.
// The separate emulator suite covers actual multipart and ranged requests.
func S3Server(t testing.TB) config.S3Config {
	t.Helper()
	var mu sync.Mutex
	data := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimPrefix(r.URL.Path, "/grasp-test/")
		body, ok := data[key]
		switch r.Method {
		case http.MethodPut:
			if ok && r.Header.Get("If-None-Match") == "*" {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			b, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data[key] = b
			w.Header().Set("ETag", `"fixture"`)
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				var result struct {
					XMLName xml.Name `xml:"ListBucketResult"`
					Keys    []string `xml:"Contents>Key"`
				}
				for k := range data {
					if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
						result.Keys = append(result.Keys, k)
					}
				}
				sort.Strings(result.Keys)
				w.Header().Set("Content-Type", "application/xml")
				_, _ = io.WriteString(w, "<ListBucketResult>")
				for _, key := range result.Keys {
					_ = xml.NewEncoder(w).Encode(struct {
						XMLName xml.Name `xml:"Contents"`
						Key     string
					}{Key: key})
				}
				_, _ = io.WriteString(w, "</ListBucketResult>")
				return
			}
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("ETag", `"fixture"`)
			http.ServeContent(w, r, key, time.Time{}, bytes.NewReader(body))
		case http.MethodDelete:
			delete(data, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return S3Config(server.URL)
}

// S3Bucket uses a private loopback endpoint and the application's S3 client.
func S3Bucket(t testing.TB) *objectstore.S3 {
	t.Helper()
	bucket, err := objectstore.NewS3(S3Server(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	return bucket
}
