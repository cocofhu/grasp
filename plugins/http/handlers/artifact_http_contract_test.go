package handlers_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

var artifactContractStamp = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

func requireArtifactContract(t *testing.T, w *httptest.ResponseRecorder, name string, status int, normalize ...func(map[string]any)) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("%s: status=%d content-type=%q body=%s, want JSON status %d", name, w.Code, w.Header().Get("Content-Type"), w.Body, status)
	}
	var got any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(normalize) != 0 {
		obj, ok := got.(map[string]any)
		if !ok {
			t.Fatalf("%s: response is not an object: %s", name, w.Body)
		}
		normalize[0](obj)
	}
	data, err := os.ReadFile("testdata/artifact_http_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]any
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	want, ok := snapshots[name]
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, want %#v", name, got, want)
	}
}

func seedArtifactContractRows(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
}

func TestArtifactNativeContracts(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	stamp := artifactContractStamp
	seedArtifactContractRows(t, hn,
		&conversationschema.Conversation{ID: "artifact-contract-session", UserID: "admin", Title: "Contract Session", CreatedAt: stamp},
		&conversationschema.Conversation{ID: "conversation-contract", UserID: "admin", CreatedAt: stamp},
		&artifactschema.Artifact{ID: "contract-report", SessionID: "artifact-contract-session", Name: "report.pdf", Kind: attachments.ArtifactKindPDF, Content: "%PDF-1.7\n", MimeType: "application/pdf", SizeBytes: 9, CreatedAt: stamp, UpdatedAt: stamp.Add(time.Hour), Revision: 2},
		&artifactschema.Artifact{ID: "contract-notes", SessionID: "conversation-contract", Name: "notes.txt", Kind: attachments.ArtifactKindText, Content: "notes", SizeBytes: 5, CreatedAt: stamp.Add(time.Second), UpdatedAt: stamp.Add(time.Second)},
		&artifactschema.ArtifactVersion{ArtifactID: "contract-report", SessionID: "artifact-contract-session", Revision: 1, Kind: attachments.ArtifactKindPDF, Content: "%PDF-1.5\n", SizeBytes: 9, CreatedAt: stamp},
		&artifactschema.Artifact{ID: "contract-delete", SessionID: "artifact-contract-session", Name: "scratch.txt", Kind: attachments.ArtifactKindText, Content: "remove", CreatedAt: stamp, UpdatedAt: stamp},
	)
	deleted := hn.do(http.MethodDelete, "/api/artifacts/contract-delete", nil)
	if deleted.Code != http.StatusNoContent || deleted.Body.Len() != 0 {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"list_filtered", "/api/artifacts?page=1&pageSize=1&sessionId=artifact-contract-session", http.StatusOK},
		{"list_grouped", "/api/artifacts?groupBy=session&page=1&pageSize=1&sessionId=conversation-contract", http.StatusOK},
		{"list_empty_page", "/api/artifacts?page=2&pageSize=1&sessionId=artifact-contract-session", http.StatusOK},
		{"detail_file", "/api/artifacts/contract-report/content", http.StatusOK},
		{"detail_first_revision", "/api/artifacts/contract-notes/content", http.StatusOK},
		{"detail_not_found", "/api/artifacts/contract-delete/content", http.StatusNotFound},
		{"versions", "/api/artifacts/contract-report/versions", http.StatusOK},
		{"versions_empty", "/api/artifacts/contract-notes/versions", http.StatusOK},
		{"version_content", "/api/artifacts/contract-report/versions/1/content", http.StatusOK},
		{"version_invalid", "/api/artifacts/contract-report/versions/zero/content", http.StatusBadRequest},
		{"version_not_found", "/api/artifacts/contract-report/versions/9/content", http.StatusNotFound},
		{"session_metadata", "/api/conversations/artifact-contract-session/artifacts", http.StatusOK},
		{"session_metadata_missing_session", "/api/conversations/nonexistent/artifacts", http.StatusNotFound},
		{"pack_missing_session", "/api/conversations/nonexistent/artifacts/pack", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := hn.do(http.MethodGet, tc.path, nil)
			requireArtifactContract(t, w, tc.name, tc.status)
			if tc.name == "detail_file" || tc.name == "detail_first_revision" {
				if want := parseJSON(t, w)["etag"]; w.Header().Get("ETag") != want {
					t.Fatalf("ETag header = %q, body %v", w.Header().Get("ETag"), want)
				}
			}
			if tc.name == "version_content" && w.Header().Get("ETag") != "" {
				t.Fatalf("version content unexpectedly sets ETag: %v", w.Header())
			}
		})
	}
	requireArtifactContract(t, hn.do(http.MethodDelete, "/api/artifacts/contract-delete", nil), "detail_not_found", http.StatusNotFound)

	packPath := "/api/conversations/artifact-contract-session/artifacts/pack"
	pack := hn.do(http.MethodGet, packPath, nil)
	rangePack := requestArtifactContract(hn, http.MethodGet, packPath, map[string]string{"Range": "bytes=0-3"})
	if pack.Code != http.StatusOK || rangePack.Code != http.StatusPartialContent || rangePack.Body.String() != "PK\x03\x04" {
		t.Fatalf("pack status=%d range status=%d bytes=%q", pack.Code, rangePack.Code, rangePack.Body)
	}
	for key, want := range map[string]string{
		"Content-Type": "application/zip", "Content-Disposition": `attachment; filename="Contract Session-artifacts.zip"; filename*=UTF-8''Contract%20Session-artifacts.zip`,
		"Last-Modified": stamp.Format(http.TimeFormat), "Content-Range": fmt.Sprintf("bytes 0-3/%d", pack.Body.Len()),
		"Content-Length": "4", "Accept-Ranges": "bytes", "ETag": "",
	} {
		if got := rangePack.Header().Get(key); got != want {
			t.Fatalf("range ZIP %s = %q, want %q", key, got, want)
		}
	}
}

func requestArtifactContract(hn *harness, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header = hn.wsHeader()
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	return w
}

func TestArtifactRawAndDownloadContracts(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	stamp := artifactContractStamp
	const payload = "%PDF-1.7\noffline fixture\n"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	seedArtifactContractRows(t, hn, &conversationschema.Conversation{ID: "file", UserID: "admin"}, &artifactschema.Artifact{ID: "contract-file", SessionID: "file", Name: "report.pdf", Kind: attachments.ArtifactKindPDF, Content: payload, MimeType: "application/pdf", SHA256: digest, SizeBytes: len(payload), CreatedAt: stamp, UpdatedAt: stamp, Revision: 1})
	base := "/api/artifacts/contract-file"
	for _, mode := range []string{"raw", "download"} {
		t.Run(mode, func(t *testing.T) {
			assertArtifactReadMode(t, hn, base, mode, payload, digest, stamp)
		})
	}
	requireArtifactContract(t, hn.do(http.MethodGet, base+"/raw?revision=0", nil), "file_bad_revision", http.StatusBadRequest)
	requireArtifactContract(t, hn.do(http.MethodGet, base+"/download?revision=2", nil), "file_missing_revision", http.StatusNotFound)
}

func assertArtifactReadMode(t *testing.T, hn *harness, base, mode, payload, digest string, stamp time.Time) {
	t.Helper()
	disposition := "inline"
	csp := "default-src 'none'; object-src 'self'; frame-ancestors 'self'"
	if mode == "download" {
		disposition = "attachment"
		csp = "sandbox; default-src 'none'"
	}
	for _, tc := range []struct {
		name, method, rangeHeader, body string
		status, length                  int
	}{
		{"full", http.MethodGet, "", payload, http.StatusOK, len(payload)},
		{"head", http.MethodHead, "", "", http.StatusOK, len(payload)},
		{"range", http.MethodGet, "bytes=0-3", "%PDF", http.StatusPartialContent, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{}
			if tc.rangeHeader != "" {
				headers["Range"] = tc.rangeHeader
			}
			w := requestArtifactContract(hn, tc.method, base+"/"+mode, headers)
			if w.Code != tc.status || w.Body.String() != tc.body {
				t.Fatalf("status=%d body=%q, want %d %q", w.Code, w.Body, tc.status, tc.body)
			}
			contentRange := ""
			if tc.status == http.StatusPartialContent {
				contentRange = fmt.Sprintf("bytes 0-3/%d", len(payload))
			}
			for key, want := range map[string]string{
				"Content-Type": "application/pdf", "Content-Disposition": disposition + "; filename=report.pdf",
				"ETag": `"` + digest + `"`, "Last-Modified": stamp.Format(http.TimeFormat),
				"Cache-Control": "private, no-cache", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": csp,
				"Accept-Ranges": "bytes", "Content-Length": strconv.Itoa(tc.length), "Content-Range": contentRange,
			} {
				if got := w.Header().Get(key); got != want {
					t.Fatalf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}
