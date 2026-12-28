package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestApplicationRootHTTPContract(t *testing.T) {
	plugintest.Requires(t, "web")
	snapshot := plugintest.NewHTTPContractSnapshot(t, "testdata/application_root_http_contract.json")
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
	unframed := httptest.NewServer(RouteInputs{}.Router(&handlers.Handlers{}, nil))
	defer unframed.Close()
	framed := httptest.NewServer(RouteInputs{}.Router(&handlers.Handlers{FrameAncestors: []string{"https://frame.example.test"}}, nil))
	defer framed.Close()

	byteRange := map[string]string{"Range": "bytes=0-8"}
	ifModified := map[string]string{"If-Modified-Since": modified.Format(http.TimeFormat)}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		snapshot.Record(unframed, "root_file", method, "/", nil, nil, http.StatusOK)
		snapshot.Record(unframed, "root_range", method, "/", nil, byteRange, http.StatusPartialContent)
		snapshot.Record(unframed, "root_multi_range", method, "/", nil, map[string]string{"Range": "bytes=0-1,5-8"}, http.StatusPartialContent)
		snapshot.Record(unframed, "root_out_of_range", method, "/", nil, map[string]string{"Range": "bytes=9999-"}, http.StatusRequestedRangeNotSatisfiable)
		snapshot.Record(unframed, "root_if_modified_since", method, "/", nil, ifModified, http.StatusNotModified)
		reset := map[string]string{"If-Unmodified-Since": modified.Add(-time.Hour).Format(http.TimeFormat)}
		snapshot.Record(unframed, "root_if_unmodified_since", method, "/", nil, reset, http.StatusPreconditionFailed)
		snapshot.Record(framed, "root_with_frames", method, "/", nil, nil, http.StatusOK)
		snapshot.Record(framed, "root_with_frames_range", method, "/", nil, byteRange, http.StatusOK)
		snapshot.Record(framed, "root_with_frames_if_modified_since", method, "/", nil, ifModified, http.StatusOK)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		snapshot.Record(unframed, "root_missing", method, "/", nil, nil, http.StatusNotFound)
		snapshot.Record(framed, "root_with_frames_missing", method, "/", nil, nil, http.StatusNotFound)
	}
	snapshot.Assert()
}
