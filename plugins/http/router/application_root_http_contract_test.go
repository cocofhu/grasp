package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestApplicationRootHTTPContract(t *testing.T) {
	plugintest.Requires(t, "web")
	snapshot := newHTTPContractSnapshot(t, "application_root_http_contract.json")
	t.Chdir(t.TempDir())
	const dist = "./web/dist"
	const original = "<!doctype html><html><head><title>Fixture</title></head><body>root test</body></html>"
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dist, "index.html")
	if err := os.WriteFile(index, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	modified := time.Date(2020, time.April, 23, 16, 30, 0, 0, time.UTC)
	if err := os.Chtimes(index, modified, modified); err != nil {
		t.Fatal(err)
	}
	getConfig := func() *config.Config { return &config.Config{} }
	unframed := httptest.NewServer(New(&handlers.Handlers{}, getConfig))
	defer unframed.Close()
	framed := httptest.NewServer(New(&handlers.Handlers{FrameAncestors: []string{"https://frame.example.test"}}, getConfig))
	defer framed.Close()

	byteRange := map[string]string{"Range": "bytes=0-8"}
	ifModified := map[string]string{"If-Modified-Since": modified.Format(http.TimeFormat)}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		snapshot.record(unframed, "root_file", method, "/", nil, nil, http.StatusOK)
		snapshot.record(unframed, "root_range", method, "/", nil, byteRange, http.StatusPartialContent)
		snapshot.record(unframed, "root_multi_range", method, "/", nil, map[string]string{"Range": "bytes=0-1,5-8"}, http.StatusPartialContent)
		snapshot.record(unframed, "root_out_of_range", method, "/", nil, map[string]string{"Range": "bytes=9999-"}, http.StatusRequestedRangeNotSatisfiable)
		snapshot.record(unframed, "root_if_modified_since", method, "/", nil, ifModified, http.StatusNotModified)
		reset := map[string]string{"If-Unmodified-Since": modified.Add(-time.Hour).Format(http.TimeFormat)}
		snapshot.record(unframed, "root_if_unmodified_since", method, "/", nil, reset, http.StatusPreconditionFailed)
		snapshot.record(framed, "root_with_frames", method, "/", nil, nil, http.StatusOK)
		snapshot.record(framed, "root_with_frames_range", method, "/", nil, byteRange, http.StatusOK)
		snapshot.record(framed, "root_with_frames_if_modified_since", method, "/", nil, ifModified, http.StatusOK)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		snapshot.record(unframed, "root_missing", method, "/", nil, nil, http.StatusNotFound)
		snapshot.record(framed, "root_with_frames_missing", method, "/", nil, nil, http.StatusNotFound)
	}
	snapshot.assert()
}
