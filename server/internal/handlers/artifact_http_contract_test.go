package handlers_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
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

// Check each live write's generated fields against its persisted row and HTTP
// header before replacing them with stable values for the structural golden.
func requireArtifactWriteContract(t *testing.T, hn *harness, w *httptest.ResponseRecorder, snapshot, runID, artifactName string) {
	t.Helper()
	requireArtifactContract(t, w, snapshot, http.StatusOK, func(obj map[string]any) {
		var persisted struct {
			ID        string
			UpdatedAt time.Time
		}
		err := hn.db.Table("artifacts").Select("id", "updated_at").
			Where("run_id = ? AND name = ?", runID, artifactName).Take(&persisted).Error
		if err != nil {
			t.Fatal(err)
		}
		if matched, _ := regexp.MatchString("^art-[0-9a-f]{8}$", persisted.ID); !matched || obj["id"] != persisted.ID {
			t.Fatalf("artifact ID = %v, persisted %q", obj["id"], persisted.ID)
		}
		stamp, ok := obj["updatedAt"].(string)
		gotTime, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil || persisted.UpdatedAt.IsZero() || !gotTime.Equal(persisted.UpdatedAt) {
			t.Fatalf("updatedAt = %v, persisted %s", obj["updatedAt"], persisted.UpdatedAt)
		}
		content, ok := obj["content"].(string)
		if !ok {
			t.Fatalf("content is not a string: %v", obj["content"])
		}
		digest := sha256.Sum256([]byte(content))
		wantETag := fmt.Sprintf(`W/"%d-%x"`, persisted.UpdatedAt.UnixNano(), digest[:8])
		if obj["etag"] != wantETag || w.Header().Get("ETag") != wantETag {
			t.Fatalf("etag = %v header = %q, want %q", obj["etag"], w.Header().Get("ETag"), wantETag)
		}
		if artifactName == "preview_annotations.json" {
			var doc struct {
				WrittenAt string `json:"writtenAt"`
			}
			if err := json.Unmarshal([]byte(content), &doc); err != nil {
				t.Fatal(err)
			}
			writtenAt, err := time.Parse(time.RFC3339, doc.WrittenAt)
			if err != nil || writtenAt.After(gotTime) || gotTime.Sub(writtenAt) >= time.Minute {
				t.Fatalf("annotation writtenAt = %q, artifact updatedAt = %s", doc.WrittenAt, gotTime)
			}
			obj["content"] = strings.Replace(content,
				`"writtenAt": `+strconv.Quote(doc.WrittenAt),
				`"writtenAt": "2026-01-02T03:04:05Z"`, 1)
		}
		obj["id"] = "<artifact-id>"
		obj["updatedAt"] = "<persisted-updated-at>"
		obj["etag"] = "<persisted-etag>"
	})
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
	hn := newHarness(t)
	stamp := artifactContractStamp
	requireArtifactContract(t, hn.do(http.MethodGet, "/api/artifacts/tree", nil), "tree_empty", http.StatusOK)
	seedArtifactContractRows(t, hn,
		&models.Run{ID: "artifact-contract-run", Title: "Contract Run", WorkflowID: "wf-art", Status: models.RunStatusCompleted, StartedAt: stamp},
		&models.Artifact{ID: "contract-report", RunID: "artifact-contract-run", NodeID: "source", WorkflowID: "wf-art", WorkflowName: "Contract Workflow", Name: "report.pdf", Kind: models.ArtifactKindPDF, Content: "%PDF-1.7\n", MimeType: "application/pdf", SizeBytes: 9, CreatedAt: stamp, UpdatedAt: stamp.Add(time.Hour), Revision: 2},
		&models.Artifact{ID: "contract-notes", RunID: "solo-contract", SessionID: "fixture-session", NodeID: "solo", Name: "notes.txt", Kind: models.ArtifactKindText, Content: "notes", SizeBytes: 5, CreatedAt: stamp.Add(time.Second), UpdatedAt: stamp.Add(time.Second)},
		&models.ArtifactVersion{ArtifactID: "contract-report", RunID: "artifact-contract-run", NodeID: "prior", Revision: 1, Kind: models.ArtifactKindPDF, Content: "%PDF-1.5\n", SizeBytes: 9, CreatedAt: stamp},
		&models.Artifact{ID: "contract-delete", RunID: "artifact-contract-run", Name: "scratch.txt", Kind: models.ArtifactKindText, Content: "remove", CreatedAt: stamp, UpdatedAt: stamp},
	)
	deleted := hn.do(http.MethodDelete, "/api/artifacts/contract-delete", nil)
	if deleted.Code != http.StatusNoContent || deleted.Body.Len() != 0 {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"list_filtered", "/api/artifacts?page=1&pageSize=1&workflowId=wf-art", http.StatusOK},
		{"list_grouped", "/api/artifacts?groupBy=run&page=1&pageSize=1&session=1", http.StatusOK},
		{"list_empty_page", "/api/artifacts?page=2&pageSize=1&workflowId=wf-art", http.StatusOK},
		{"list_conflicting_filters", "/api/artifacts?workflowId=wf-art&session=1", http.StatusBadRequest},
		{"tree", "/api/artifacts/tree", http.StatusOK},
		{"detail_file", "/api/artifacts/contract-report/content", http.StatusOK},
		{"detail_legacy_revision", "/api/artifacts/contract-notes/content", http.StatusOK},
		{"detail_not_found", "/api/artifacts/contract-delete/content", http.StatusNotFound},
		{"versions", "/api/artifacts/contract-report/versions", http.StatusOK},
		{"versions_empty", "/api/artifacts/contract-notes/versions", http.StatusOK},
		{"version_content", "/api/artifacts/contract-report/versions/1/content", http.StatusOK},
		{"version_invalid", "/api/artifacts/contract-report/versions/zero/content", http.StatusBadRequest},
		{"version_not_found", "/api/artifacts/contract-report/versions/9/content", http.StatusNotFound},
		{"run_metadata", "/api/runs/artifact-contract-run/artifacts", http.StatusOK},
		{"run_metadata_missing_run", "/api/runs/nonexistent/artifacts", http.StatusOK},
		{"pack_missing_run", "/api/runs/nonexistent/artifacts/pack", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := hn.do(http.MethodGet, tc.path, nil)
			requireArtifactContract(t, w, tc.name, tc.status)
			if tc.name == "detail_file" || tc.name == "detail_legacy_revision" {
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

	packPath := "/api/runs/artifact-contract-run/artifacts/pack"
	pack := hn.do(http.MethodGet, packPath, nil)
	rangePack := requestArtifactContract(hn, http.MethodGet, packPath, map[string]string{"Range": "bytes=0-3"})
	if pack.Code != http.StatusOK || rangePack.Code != http.StatusPartialContent || rangePack.Body.String() != "PK\x03\x04" {
		t.Fatalf("pack status=%d range status=%d bytes=%q", pack.Code, rangePack.Code, rangePack.Body)
	}
	for key, want := range map[string]string{
		"Content-Type": "application/zip", "Content-Disposition": `attachment; filename="Contract Run-artifacts.zip"; filename*=UTF-8''Contract%20Run-artifacts.zip`,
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
	hn := newHarness(t)
	stamp := artifactContractStamp
	const payload = "%PDF-1.7\noffline fixture\n"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	seedArtifactContractRows(t, hn, &models.Artifact{ID: "contract-file", Name: "report.pdf", Kind: models.ArtifactKindPDF, Content: payload, MimeType: "application/pdf", SHA256: digest, SizeBytes: len(payload), CreatedAt: stamp, UpdatedAt: stamp, Revision: 1})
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

func TestArtifactPublicContracts(t *testing.T) {
	hn := newHarness(t)
	runID := "run-public-contract"
	seedInboxReview(t, hn, runID, "research", false)
	stamp := artifactContractStamp
	seedArtifactContractRows(t, hn, &models.Artifact{ID: "shared-contract", RunID: runID, WorkflowID: "private-to-run", NodeID: "research", Name: "notes.txt", Kind: models.ArtifactKindText, Content: "review notes", SizeBytes: 12, CreatedAt: stamp, UpdatedAt: stamp})
	share := func(node string) map[string]string {
		w := hn.do(http.MethodPost, "/api/runs/"+runID+"/nodes/"+node+"/share-link", map[string]any{"permissionPreset": "full", "ttlTier": "8h"})
		if w.Code != http.StatusOK {
			t.Fatalf("issue share: %d %s", w.Code, w.Body)
		}
		_, token, ok := strings.Cut(parseJSON(t, w)["url"].(string), "#t=")
		if !ok || token == "" {
			t.Fatal("share response has no token")
		}
		return map[string]string{headerShareToken: token}
	}
	root := "/public/approvals/artifacts"
	content := root + "/notes.txt/content"
	review, gate := share("research"), share("hg-r")
	for _, tc := range []struct {
		name, path string
		headers    map[string]string
		status     int
	}{
		{"public_list", root, review, http.StatusOK},
		{"public_content", content, review, http.StatusOK},
		{"public_invalid", root, nil, http.StatusOK},
		{"public_invalid", content, nil, http.StatusOK},
		{"public_review_required", root, gate, http.StatusForbidden},
		{"public_not_found", root + "/missing.txt/content", review, http.StatusNotFound},
	} {
		w := hn.doPublic(http.MethodGet, tc.path, nil, tc.headers)
		requireArtifactContract(t, w, tc.name, tc.status)
		if tc.name == "public_content" && w.Header().Get("ETag") != parseJSON(t, w)["etag"] {
			t.Fatalf("public content ETag disagrees with body: %v %s", w.Header(), w.Body)
		}
	}
	for _, path := range []string{root, content} {
		w := hn.doPublic(http.MethodOptions, path, nil, map[string]string{
			"Origin": "https://example.test", "Access-Control-Request-Method": http.MethodGet,
		})
		if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
			t.Fatalf("OPTIONS %s = %d %s", path, w.Code, w.Body)
		}
		for header, want := range map[string]string{
			"Access-Control-Allow-Origin": "", "Access-Control-Allow-Methods": "", "Access-Control-Allow-Headers": "",
			"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		} {
			if got := w.Header().Get(header); got != want {
				t.Fatalf("OPTIONS %s %s = %q, want %q", path, header, got, want)
			}
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("OPTIONS %s did not set frame CSP: %v", path, w.Header())
		}
	}
}
