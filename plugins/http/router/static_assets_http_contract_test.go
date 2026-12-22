package router

import (
	"crypto/sha256"
	"fmt"
	"github.com/cocofhu/grasp/internal/plugintest"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestApplicationStaticAssetsHTTPContract(t *testing.T) {
	plugintest.Requires(t, "web")
	snapshot := newHTTPContractSnapshot(t, "static_assets_http_contract.json")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "public", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	icon := read("favicon.ico")
	font := read("fonts/inter-latin-400-normal.woff2")
	t.Chdir(t.TempDir())

	files := []struct {
		name, path, missing string
		content             []byte
	}{
		{"asset", "/assets/chunks/mock.js", "/assets/chunks/missing.js", []byte("console.log('static fixture');")},
		{"font", "/fonts/inter-latin-400-normal.woff2", "/fonts/missing.woff2", font},
		{"favicon", "/favicon.ico", "/favicon.ico", icon},
	}
	modified := time.Date(2020, time.April, 23, 16, 30, 0, 0, time.UTC)
	for _, file := range files {
		path := filepath.Join("web/dist", file.path[1:])
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, file.content, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll("web/dist/fonts/empty", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"web/dist/assets/chunks", "web/dist/fonts/empty"} {
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}

	srv := httptest.NewServer(New(&handlers.Handlers{}, func() *config.Config { return &config.Config{} }))
	defer srv.Close()
	srv.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	date := modified.Format(http.TimeFormat)
	oldDate := modified.Add(-time.Hour).Format(http.TimeFormat)
	methods := []string{http.MethodGet, http.MethodHead}
	capture := func(name, method, path string, headers map[string]string, status int, mediaType string) {
		t.Helper()
		responseHeaders, body := snapshot.record(srv, name, method, path, nil, headers, status)
		snapshotStaticAsset(t, &snapshot.actual[len(snapshot.actual)-1], responseHeaders, body, mediaType)
	}
	for _, file := range files {
		mediaType := mime.TypeByExtension(filepath.Ext(file.path))
		if mediaType == "" {
			mediaType = http.DetectContentType(file.content)
		}
		for _, method := range methods {
			capture(file.name+"_whole", method, file.path, nil, http.StatusOK, mediaType)
			capture(file.name+"_range", method, file.path, map[string]string{"Range": "bytes=2-5"}, http.StatusPartialContent, mediaType)
			capture(file.name+"_multi_range", method, file.path, map[string]string{"Range": "bytes=0-1,6-7"}, http.StatusPartialContent, mediaType)
			capture(file.name+"_out_of_range", method, file.path, map[string]string{"Range": "bytes=99999999-"}, http.StatusRequestedRangeNotSatisfiable, mediaType)
			capture(file.name+"_bad_range", method, file.path, map[string]string{"Range": "bytes=bad"}, http.StatusRequestedRangeNotSatisfiable, mediaType)
			capture(file.name+"_not_modified", method, file.path, map[string]string{"If-Modified-Since": date}, http.StatusNotModified, mediaType)
			capture(file.name+"_stale_precondition", method, file.path, map[string]string{"If-Unmodified-Since": oldDate}, http.StatusPreconditionFailed, mediaType)
			capture(file.name+"_if_range_match", method, file.path, map[string]string{"Range": "bytes=2-5", "If-Range": date}, http.StatusPartialContent, mediaType)
			capture(file.name+"_if_range_stale", method, file.path, map[string]string{"Range": "bytes=2-5", "If-Range": oldDate}, http.StatusOK, mediaType)
		}
	}
	if err := os.Remove("web/dist/favicon.ico"); err != nil {
		t.Fatal(err)
	}
	for _, method := range methods {
		for _, file := range files {
			capture(file.name+"_missing", method, file.missing, nil, http.StatusNotFound, "")
		}
		for _, path := range []string{"/assets/chunks", "/fonts/empty"} {
			capture("directory_redirect", method, path, nil, http.StatusMovedPermanently, "")
			capture("directory_without_index", method, path+"/", nil, http.StatusNotFound, "")
		}
	}
	snapshot.assert()
}

func snapshotStaticAsset(t *testing.T, capture *httpResponseSnapshot, headers http.Header, body []byte, mediaType string) {
	t.Helper()
	const fileMediaType = "<file media type>"
	for _, key := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers", "Cache-Control", "Expires", "Location"} {
		if value := headers.Get(key); value != "" {
			capture.Headers[key] = value
		}
	}
	multipart := strings.HasPrefix(headers.Get("Content-Type"), "multipart/byteranges")
	if !multipart && (capture.Status == http.StatusOK || capture.Status == http.StatusPartialContent) {
		if got := headers.Get("Content-Type"); got != mediaType {
			t.Errorf("%s %s media type %q, want %q", capture.Method, capture.Name, got, mediaType)
		}
		capture.Headers["Content-Type"] = fileMediaType
	}
	if len(body) == 0 {
		return
	}
	digest := map[string]any{"length": float64(len(body))}
	if multipart {
		parts := capture.Body.([]any)
		for _, part := range parts {
			fields := part.(map[string]any)
			if got := fields["Content-Type"]; got != mediaType {
				t.Errorf("%s %s multipart media type %q, want %q", capture.Method, capture.Name, got, mediaType)
			}
			fields["Content-Type"] = fileMediaType
			fields["sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(fields["body"].(string))))
			delete(fields, "body")
		}
		digest["parts"] = parts
	} else {
		digest["sha256"] = fmt.Sprintf("%x", sha256.Sum256(body))
		if capture.Status >= http.StatusBadRequest {
			digest["text"] = string(body)
		}
	}
	capture.Body = digest
}
