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
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
)

const v1FixtureWorkflow = "wf-contract"

func requestV1(hn *harness, method, path, key, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Accept-Language", "en")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	result := httptest.NewRecorder()
	hn.r.ServeHTTP(result, req)
	return result
}

func decodeV1Snapshot(t *testing.T, data []byte) any {
	t.Helper()
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("decode v1 JSON %q: %v", data, err)
	}
	return parsed
}

func readV1Response(t *testing.T, result *httptest.ResponseRecorder, status int) any {
	t.Helper()
	if result.Code != status || result.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("response status=%d content-type=%q body=%s, want JSON status %d", result.Code, result.Header().Get("Content-Type"), result.Body, status)
	}
	if got := result.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
	}
	if status == http.StatusUnauthorized && result.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("unauthorized response added a WWW-Authenticate challenge")
	}
	return decodeV1Snapshot(t, result.Body.Bytes())
}

func requireV1Snapshot(t *testing.T, samples map[string]json.RawMessage, name string, response any) {
	t.Helper()
	data, ok := samples[name]
	if !ok {
		t.Fatalf("missing v1 snapshot %q", name)
	}
	want := decodeV1Snapshot(t, data)
	if !reflect.DeepEqual(response, want) {
		got, _ := json.Marshal(response)
		t.Fatalf("v1 snapshot %s:\ngot  %s\nwant %s", name, got, data)
	}
}

func TestV1ContractSnapshots(t *testing.T) {
	hn := newHarness(t)
	seedPublishedWorkflow(t, hn, v1FixtureWorkflow)
	seedPublishedWorkflow(t, hn, "wf-contract-other")
	key := createAPIKey(t, hn, v1FixtureWorkflow, "Contract")
	graph := minimalGraph()
	requiredGraph := minimalGraph()
	requiredGraph.Variables = []models.Variable{{Name: "question", Type: models.VariableTypeString, Ask: true, Required: true}}
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("# hi")))
	env := []models.EnvEntry{{Key: "EXAMPLE_PUBLIC", Value: "visible"}, {Key: "EXAMPLE_PRIVATE", Value: "fixture-secret-env", Secret: true}}
	for _, row := range []any{
		&workflowtest.Definition{ID: "wf-contract-draft", Name: "Contract Draft", Graph: graph},
		&workflowtest.Definition{ID: "wf-contract-required", Name: "Contract Required", Version: 1, PublishedVersion: 1, Graph: requiredGraph},
		&workflowtest.Version{WorkflowID: "wf-contract-required", Version: 1, Graph: requiredGraph},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "in"}, ID: "run-contract-complete", WorkflowID: v1FixtureWorkflow, Status: models.RunStatusCompleted, Trigger: models.TriggerAPI, Graph: graph},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "in"}, ID: "run-contract-active", WorkflowID: v1FixtureWorkflow, Status: models.RunStatusWaitingHuman, Trigger: models.TriggerManual, Graph: graph, SandboxEnv: env},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "in"}, ID: "run-contract-failed", WorkflowID: v1FixtureWorkflow, Status: models.RunStatusFailed, Trigger: models.TriggerAPI, Graph: graph},
		&models.Run{ID: "run-contract-foreign", WorkflowID: "wf-contract-other", Status: models.RunStatusCompleted, Trigger: models.TriggerAPI, Graph: graph},
		&models.StateRun{RunID: "run-contract-active", NodeID: "in", Iteration: 1, Status: models.NodeRunStatusWaitingHuman},
		&models.StateRun{RunID: "run-contract-failed", NodeID: "in", Iteration: 1, Status: models.NodeRunStatusFailed, Error: "in: fixture failure"},
		&models.SandboxLog{Name: "contract-failure-log", RunID: "run-contract-failed", NodeID: "in", Content: "fixture log"},
		&models.Artifact{ID: "art-contract", RunID: "run-contract-complete", WorkflowID: v1FixtureWorkflow, Name: "out.md", Kind: models.ArtifactKindMarkdown, Content: "# hi", SizeBytes: 4, Revision: 3, SHA256: digest, CreatedAt: stamp, UpdatedAt: stamp},
		&models.Artifact{ID: "art-contract-other", RunID: "run-contract-complete", WorkflowID: v1FixtureWorkflow, Name: "notes.txt", Kind: models.ArtifactKindText, Content: "notes", SizeBytes: 5, CreatedAt: stamp.Add(time.Second)},
		&models.Artifact{ID: "art-contract-foreign", RunID: "run-contract-foreign", WorkflowID: "wf-contract-other", Name: "foreign.txt", Kind: models.ArtifactKindText, Content: "outside", SizeBytes: 7},
		&models.ArtifactVersion{ArtifactID: "art-contract", RunID: "run-contract-complete", Revision: 1, Kind: models.ArtifactKindMarkdown, Content: "old", SizeBytes: 3, CreatedAt: stamp.Add(-time.Hour)},
		&models.ArtifactVersion{ArtifactID: "art-contract", RunID: "run-contract-complete", Revision: 2, Kind: models.ArtifactKindImage, Content: "AQID", SizeBytes: 3, CreatedAt: stamp.Add(-time.Minute)},
	} {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	// The current row authorizes the request while the legacy revision fails when opened.
	damage := hn.db.Table("artifact_versions").Where("artifact_id = ? AND revision = ?", "art-contract", 2).
		UpdateColumn("content", "invalid legacy image encoding")
	if damage.Error != nil || damage.RowsAffected != 1 {
		t.Fatalf("seed unavailable payload: %v, affected %d", damage.Error, damage.RowsAffected)
	}
	draftKey := createAPIKey(t, hn, "wf-contract-draft", "Draft")
	requiredKey := createAPIKey(t, hn, "wf-contract-required", "Required")
	data, err := os.ReadFile("testdata/v1_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]json.RawMessage
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	t.Run("session cookie without Bearer", func(t *testing.T) {
		result := requestV1(hn, http.MethodGet, "/v1/runs/run-contract-complete", "", "",
			map[string]string{"Cookie": "cf_session=" + hn.cookie})
		requireV1Snapshot(t, snapshots, "unauthorized", readV1Response(t, result, http.StatusUnauthorized))
	})

	startPath := "/v1/workflows/" + v1FixtureWorkflow + "/runs"
	assertV1StartContracts(t, hn, key, startPath, env, snapshots)

	for _, tt := range []struct {
		name, method, path, key, body, snapshot string
		status                                  int
	}{
		{"unauthenticated", http.MethodGet, "/v1/runs/run-contract-complete", "", "", "unauthorized", 401},
		{"invalid Bearer", http.MethodGet, "/v1/runs/run-contract-complete", "invalid", "", "unauthorized", 401},
		{"start across workflows", http.MethodPost, "/v1/workflows/wf-contract-other/runs", key, "{", "workflow_not_found", 404},
		{"start malformed JSON", http.MethodPost, startPath, key, "{", "invalid_request_body", 400},
		{"start invalid trigger", http.MethodPost, startPath, key, `{"trigger":"Manual"}`, "invalid_trigger", 400},
		{"start invalid tag", http.MethodPost, startPath, key, `{"tags":["bad tag"]}`, "invalid_tag", 400},
		{"start draft", http.MethodPost, "/v1/workflows/wf-contract-draft/runs", draftKey, "", "workflow_not_published", 400},
		{"start missing required input", http.MethodPost, "/v1/workflows/wf-contract-required/runs", requiredKey, "", "input_required", 400},
		{"run active uses masked environment", http.MethodGet, "/v1/runs/run-contract-active", key, "", "active", 200},
		{"run completed omits conditional fields", http.MethodGet, "/v1/runs/run-contract-complete", key, "", "completed", 200},
		{"run failed includes display error", http.MethodGet, "/v1/runs/run-contract-failed", key, "", "failed", 200},
		{"run missing", http.MethodGet, "/v1/runs/missing", key, "", "run_not_found", 404},
		{"run across workflows", http.MethodGet, "/v1/runs/run-contract-foreign", key, "", "run_not_found", 404},
		{"artifacts in chronological order", http.MethodGet, "/v1/runs/run-contract-complete/artifacts", key, "", "artifacts", 200},
		{"empty artifacts", http.MethodGet, "/v1/runs/run-contract-active/artifacts", key, "", "empty_artifacts", 200},
		{"artifacts across workflows", http.MethodGet, "/v1/runs/run-contract-foreign/artifacts", key, "", "run_not_found", 404},
		{"download missing artifact", http.MethodGet, "/v1/artifacts/missing/download", key, "", "artifact_not_found", 404},
		{"download across workflows", http.MethodGet, "/v1/artifacts/art-contract-foreign/download?revision=0", key, "", "artifact_not_found", 404},
		{"download invalid revision", http.MethodGet, "/v1/artifacts/art-contract/download?revision=0", key, "", "invalid_revision", 400},
		{"download missing revision", http.MethodGet, "/v1/artifacts/art-contract/download?revision=4", key, "", "revision_not_found", 404},
		{"download unavailable bytes", http.MethodGet, "/v1/artifacts/art-contract/download?revision=2", key, "", "file_unavailable", 503},
		{"cancel completed run", http.MethodPost, "/v1/runs/run-contract-complete/cancel", key, "", "request_invalid", 400},
		{"cancel across workflows", http.MethodPost, "/v1/runs/run-contract-foreign/cancel", key, "", "run_not_found", 404},
		{"cancel active run", http.MethodPost, "/v1/runs/run-contract-active/cancel", key, "", "cancelled", 200},
		{"cancel already cancelled run", http.MethodPost, "/v1/runs/run-contract-active/cancel", key, "", "cancelled", 200},
		{"cancel already failed run", http.MethodPost, "/v1/runs/run-contract-failed/cancel", key, "", "cancelled", 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := requestV1(hn, tt.method, tt.path, tt.key, tt.body, nil)
			requireV1Snapshot(t, snapshots, tt.snapshot, readV1Response(t, result, tt.status))
		})
	}
	for id, status := range map[string]models.RunStatus{"run-contract-active": models.RunStatusCancelled, "run-contract-failed": models.RunStatusFailed} {
		if row, ok := hn.h.Runs.Get(id); !ok || row.Status != status {
			t.Fatalf("persisted status of %s = %q, want %q", id, row.Status, status)
		}
	}

	t.Run("download file contract", func(t *testing.T) {
		assertV1DownloadContracts(t, hn, key, digest)
	})

	t.Run("start while halted", func(t *testing.T) {
		hn.engine().Halt()
		result := requestV1(hn, http.MethodPost, startPath, key, "", nil)
		requireV1Snapshot(t, snapshots, "server_halting", readV1Response(t, result, http.StatusServiceUnavailable))
	})
}

func assertV1StartContracts(t *testing.T, hn *harness, key, startPath string, env []models.EnvEntry, snapshots map[string]json.RawMessage) {
	t.Helper()
	runIDPattern := regexp.MustCompile("^run-[0-9a-f]{8}$")
	starts := []struct {
		name, body, trigger string
		env                 []models.EnvEntry
		tags                []string
	}{
		{name: "no body defaults to API", trigger: models.TriggerAPI, tags: []string{}},
		{
			name:    "body supports normalized workflow inputs",
			body:    `{"inputs":{"question":"fixture input"},"trigger":" manual ","tags":[" contract ","release/fixture","contract"],"env":[{"key":"EXAMPLE_PUBLIC","value":"visible"},{"key":"EXAMPLE_PRIVATE","value":"fixture-secret-env","secret":true}]}`,
			trigger: models.TriggerManual, env: env, tags: []string{"contract", "release/fixture"},
		},
	}
	for _, start := range starts {
		t.Run(start.name, func(t *testing.T) {
			response, ok := readV1Response(t, requestV1(hn, http.MethodPost, startPath, key, start.body, nil), http.StatusOK).(map[string]any)
			if !ok {
				t.Fatal("start response is not an object")
			}
			id, ok := response["run_id"].(string)
			if !ok || !runIDPattern.MatchString(id) {
				t.Fatalf("invalid generated run ID: %v", response["run_id"])
			}
			row, ok := hn.h.Runs.Get(id)
			if !ok || row.ID != id || row.WorkflowID != v1FixtureWorkflow || row.WorkflowVersion != 1 || row.Trigger != start.trigger {
				t.Fatalf("created run %q does not match the requested published workflow and trigger", id)
			}
			if !reflect.DeepEqual(row.Tags, start.tags) || !reflect.DeepEqual(row.SandboxEnv, start.env) {
				t.Fatalf("created run %q did not persist the submitted tags and environment", id)
			}
			if start.body != "" && row.Inputs["question"] != "fixture input" {
				t.Fatalf("created run %q did not persist the submitted input", id)
			}
			response["run_id"] = "<generated-run-id>"
			requireV1Snapshot(t, snapshots, "started", response)
		})
	}
}

func assertV1DownloadContracts(t *testing.T, hn *harness, key, digest string) {
	t.Helper()
	path := "/v1/artifacts/art-contract/download"
	etag := `"` + digest + `"`
	oldETag := fmt.Sprintf("\"%x\"", sha256.Sum256([]byte("old")))
	for _, tt := range []struct {
		name, suffix, body string
		request, response  map[string]string
		status             int
	}{
		{"full", "", "# hi", nil, map[string]string{
			"Content-Type": "application/octet-stream", "Content-Disposition": "attachment; filename=out.md",
			"X-Content-Type-Options": "nosniff", "Content-Security-Policy": "sandbox; default-src 'none'",
			"Cache-Control": "private, no-cache", "Accept-Ranges": "bytes", "Content-Length": "4",
			"ETag": etag, "Last-Modified": "Fri, 02 Jan 2026 03:04:05 GMT",
		}, 200},
		{"history", "?revision=1", "old", nil, map[string]string{
			"Content-Length": "3", "ETag": oldETag, "Last-Modified": "Fri, 02 Jan 2026 02:04:05 GMT",
		}, 200},
		{"single range", "", "# ", map[string]string{"Range": "bytes=0-1"}, map[string]string{
			"Content-Range": "bytes 0-1/4", "Content-Length": "2", "ETag": etag,
		}, 206},
		{"not modified", "", "", map[string]string{"If-None-Match": etag}, map[string]string{
			"ETag": etag, "Content-Type": "", "Content-Length": "", "Last-Modified": "",
		}, 304},
		{"precondition failed", "", "", map[string]string{"If-Match": `"different"`}, map[string]string{"ETag": etag}, 412},
		{"unsatisfiable range", "", "invalid range: failed to overlap\n", map[string]string{"Range": "bytes=8-9"}, map[string]string{
			"Content-Range": "bytes */4", "Content-Type": "text/plain; charset=utf-8",
		}, 416},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := requestV1(hn, http.MethodGet, path+tt.suffix, key, "", tt.request)
			if result.Code != tt.status || result.Body.String() != tt.body {
				t.Fatalf("download status=%d body=%q, want %d %q", result.Code, result.Body, tt.status, tt.body)
			}
			for header, want := range tt.response {
				if got := result.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
		})
	}
}
