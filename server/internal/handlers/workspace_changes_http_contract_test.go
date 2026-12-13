package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/workspacechanges/workspacechangestest"
)

const changesPrivateCache = "private, no-store"

func requireWorkspaceChangesContract(t *testing.T, resp *httptest.ResponseRecorder, sample string, status int, cache string) {
	t.Helper()
	if resp.Code != status || resp.Header().Get("Content-Type") != "application/json; charset=utf-8" || resp.Header().Get("Cache-Control") != cache {
		t.Fatalf("%s status=%d headers=%v body=%s, want status=%d JSON cache=%q", sample, resp.Code, resp.Header(), resp.Body, status, cache)
	}
	var actual map[string]any
	if err := json.Unmarshal(resp.Body.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/workspace_changes_http_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]map[string]any
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	want, ok := snapshots[sample]
	if !ok || !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s: got %#v, want %#v", sample, actual, want)
	}
}

func seedWorkspaceChangesContractRows(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		var err error
		switch row := row.(type) {
		case *workspacechangestest.Baseline:
			err = workspacechangestest.CreateBaseline(hn.db, row)
		case *workspacechangestest.Snapshot:
			err = workspacechangestest.CreateSnapshot(hn.db, row)
		case *workspacechangestest.Content:
			err = workspacechangestest.CreateContent(hn.db, row)
		default:
			err = hn.db.Create(row).Error
		}
		if err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
}

// This hook exercises the real refresh and comparison paths with a fixed
// captured tree. The previously recorded comparison is still current.
func workspaceChangesCaptureRequest(t *testing.T, input io.Reader) {
	t.Helper()
	if input == nil {
		t.Fatal("missing workspace Git script")
	}
	script, err := io.ReadAll(input)
	if err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(string(script), `request = json.loads(base64.b64decode("`)
	encoded, _, found := strings.Cut(tail, `"`)
	if !ok || !found {
		t.Fatal("workspace Git script is missing the request")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Operation    string                       `json:"operation"`
		Repositories []sandbox.WorkspaceTreeQuery `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	if req.Operation != "capture" || len(req.Repositories) != 1 || req.Repositories[0] != (sandbox.WorkspaceTreeQuery{Directory: "project"}) {
		t.Fatalf("unexpected refresh capture request: %+v", req)
	}
}

func seedWorkspaceChangesHTTPContract(t *testing.T, hn *harness) {
	t.Helper()
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	repos := []models.SessionRepo{{Name: "Project", RepoDirName: "project"}}
	trees := map[string]workspacechangestest.Tree{"project": {Ref: "base-tree", Head: "base-head", Branch: "main"}}
	runSandbox := models.Sandbox{
		Name: "run-checkout", Purpose: models.SandboxPurposeRun, RunID: "changes-run", NodeID: "review",
		Status: models.SandboxStatusRunning, CreatedAt: stamp, UpdatedAt: stamp,
	}
	soloSandbox := models.Sandbox{
		Name: "solo-checkout", Purpose: models.SandboxPurposeSolo, ThreadID: "changes-solo",
		Status: models.SandboxStatusRunning, CreatedAt: stamp, UpdatedAt: stamp,
	}
	seedWorkspaceChangesContractRows(t, hn, &runSandbox, &soloSandbox,
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin"}, ID: "changes-run", Status: models.RunStatusRunning, Repos: repos, StartedAt: stamp},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin"}, ID: "changes-finished", Status: models.RunStatusCompleted, Repos: repos, StartedAt: stamp},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin"}, ID: "changes-pending", Status: models.RunStatusRunning, Repos: repos, StartedAt: stamp},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin"}, ID: "changes-unavailable", Status: models.RunStatusRunning, Repos: repos, StartedAt: stamp},
		&models.Run{ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin"}, ID: "changes-no-repos", Status: models.RunStatusCompleted, StartedAt: stamp},
		&workspacechangestest.Baseline{OwnerKind: models.WorkspaceChangesRun, OwnerID: "changes-run", Trees: trees},
		&workspacechangestest.Baseline{OwnerKind: models.WorkspaceChangesRun, OwnerID: "changes-pending", Trees: trees},
	)
	seedWorkspaceChangesContractRows(t, hn,
		&models.SoloSession{ID: "changes-solo", UserID: "admin", SandboxID: soloSandbox.ID, Restarts: 2, Repos: repos, Status: models.SoloStatusRunning},
		&models.SoloSession{ID: "changes-hidden", UserID: "other-account", Repos: repos, Status: models.SoloStatusRunning},
		&workspacechangestest.Baseline{OwnerKind: models.WorkspaceChangesSolo, OwnerID: "changes-solo", Generation: 2, Trees: trees},
	)
	hn.fg.Seed(runSandbox.Name)
	hn.fg.Seed(soloSandbox.Name)

	linesAdded, linesDeleted := 2, 0
	project := workspacechangestest.Repository{
		Name: "Project", Directory: "project", Branch: "topic", BaseBranch: "main",
		BaseSHA: "base-head", HeadSHA: "new-head", From: "base-tree", To: "new-tree",
		Added: linesAdded, Deleted: linesDeleted, FileCount: 2,
		Files: []workspacechangestest.Path{
			{ID: "changed-text", Path: "docs/after.md", PreviousPath: "docs/before.md", Status: models.WorkspaceChangeStatusRenamed,
				Added: &linesAdded, Deleted: &linesDeleted, HasPatch: true, HasBefore: true, HasAfter: true},
			{ID: "changed-binary", Path: "assets/binary.dat", Status: models.WorkspaceChangeStatusModified},
		},
	}
	run := workspacechangestest.Snapshot{
		ID: "run-snapshot", OwnerKind: models.WorkspaceChangesRun, OwnerID: "changes-run",
		Workspace: runSandbox.Name, NodeID: runSandbox.NodeID, CapturedAt: stamp,
		Repos: []workspacechangestest.Repository{project},
	}
	turn := run
	turn.ID, turn.TurnID, turn.Iteration, turn.Interrupted = "turn-snapshot", "review-turn", 3, true
	turn.CapturedAt = stamp.Add(time.Minute)
	finished := run
	finished.ID, finished.OwnerID, finished.Workspace = "finished-snapshot", "changes-finished", "retired-checkout"
	finished.Repos = []workspacechangestest.Repository{project, {Name: "Unavailable", Directory: "unavailable", Unavailable: true, Files: []workspacechangestest.Path{}}}
	solo := workspacechangestest.Snapshot{
		ID: "solo-current", OwnerKind: models.WorkspaceChangesSolo, OwnerID: "changes-solo", Generation: 2,
		Workspace: soloSandbox.Name, CapturedAt: stamp, Repos: []workspacechangestest.Repository{project},
	}
	oldSolo := solo
	oldSolo.ID, oldSolo.Generation, oldSolo.Workspace = "solo-history", 1, "previous-checkout"
	oldSolo.CapturedAt = stamp.Add(time.Hour) // A later date cannot bypass the list's generation filter.
	seedWorkspaceChangesContractRows(t, hn, &run, &turn, &finished, &solo, &oldSolo,
		&workspacechangestest.Content{SnapshotID: run.ID, FileID: "changed-text", Patch: []byte("@@ -0,0 +1 @@\n+new\n"), After: []byte("new\n")},
		&workspacechangestest.Content{SnapshotID: solo.ID, FileID: "changed-text", Patch: []byte("@@ -0,0 +1 @@\n+solo\n"), After: []byte("solo\n")},
		&workspacechangestest.Content{SnapshotID: oldSolo.ID, FileID: "changed-text", Patch: []byte("@@ -1 +1 @@\n-old\n+historic\n"), Before: []byte("old\n"), After: []byte("historic\n")},
	)
}

func TestWorkspaceChangesHTTPContracts(t *testing.T) {
	hn := newHarness(t)
	module := workspacechangestest.NewModule(hn.db)
	hn.h.Changes = module.Reader()
	hn.sandboxService().SetWorkspaceChanges(module.Bind)
	hn.h.Solo = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	seedWorkspaceChangesHTTPContract(t, hn)

	captures := 0
	captureFailed := false
	t.Cleanup(sandbox.SetExecHook(func(_ context.Context, _ string, _ int, command string, input io.Reader) ([]byte, error) {
		if !strings.Contains(command, "python3") {
			t.Fatalf("unexpected sandbox command: %s", command)
		}
		workspaceChangesCaptureRequest(t, input)
		captures++
		if captureFailed {
			return nil, errors.New("fixture Git capture failed")
		}
		return []byte(`[{"ref":"new-tree","head":"new-head","branch":"topic"}]`), nil
	}))

	const runPath = "/api/runs/changes-run/changes"
	const finishedPath = "/api/runs/changes-finished/changes"
	const soloPath = "/api/solo/sessions/changes-solo/changes"
	const hiddenPath = "/api/solo/sessions/changes-hidden/changes"
	for _, tc := range []struct {
		sample, method, path string
		status               int
	}{
		{"run_ready", http.MethodGet, runPath + "?nodeId=review", http.StatusOK},
		{"run_ready", http.MethodPost, runPath + "/refresh?workspace=run-checkout", http.StatusOK},
		{"run_archived", http.MethodGet, finishedPath, http.StatusOK},
		{"run_turn", http.MethodGet, runPath + "?scope=turn&turnId=review-turn&nodeId=review&iteration=3", http.StatusOK},
		{"unavailable", http.MethodGet, runPath + "?scope=turn&turnId=review-turn&nodeId=review&iteration=2", http.StatusOK},
		{"pending", http.MethodGet, "/api/runs/changes-pending/changes", http.StatusOK},
		{"unavailable", http.MethodGet, "/api/runs/changes-unavailable/changes", http.StatusOK},
		{"no_repositories", http.MethodGet, "/api/runs/changes-no-repos/changes", http.StatusOK},
		{"run_file", http.MethodGet, runPath + "/run-snapshot/files/changed-text", http.StatusOK},
		{"empty_file", http.MethodGet, runPath + "/run-snapshot/files/changed-binary", http.StatusOK},
		{"change_not_found", http.MethodGet, runPath + "/run-snapshot/files/missing", http.StatusNotFound},
		{"change_not_found", http.MethodGet, finishedPath + "/run-snapshot/files/changed-text", http.StatusNotFound},
		{"refresh_blocked", http.MethodPost, finishedPath + "/refresh", http.StatusConflict},
		{"refresh_blocked", http.MethodPost, runPath + "/refresh?scope=turn", http.StatusConflict},
		{"solo_ready", http.MethodGet, soloPath, http.StatusOK},
		{"solo_ready", http.MethodPost, soloPath + "/refresh", http.StatusOK},
		{"solo_file", http.MethodGet, soloPath + "/solo-current/files/changed-text", http.StatusOK},
		{"solo_history_file", http.MethodGet, soloPath + "/solo-history/files/changed-text", http.StatusOK},
		{"change_not_found", http.MethodGet, soloPath + "/run-snapshot/files/changed-text", http.StatusNotFound},
		{"refresh_blocked", http.MethodPost, soloPath + "/refresh?workspace=run-checkout", http.StatusConflict},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			requireWorkspaceChangesContract(t, hn.do(tc.method, tc.path, nil), tc.sample, tc.status, changesPrivateCache)
		})
	}
	if captures != 2 {
		t.Fatalf("capture requests = %d, want one for each successful refresh", captures)
	}
	captureFailed = true
	requireWorkspaceChangesContract(t, hn.do(http.MethodPost, runPath+"/refresh", nil), "changes_unavailable", http.StatusServiceUnavailable, changesPrivateCache)
	if captures != 3 {
		t.Fatalf("capture requests = %d after the failed refresh, want 3", captures)
	}
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, "/api/runs/missing/changes", nil), "run_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, hiddenPath, nil), "session_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, hiddenPath+"/solo-history/files/changed-text", nil), "session_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.doWithCookie(http.MethodGet, runPath, nil, ""), "session_required", http.StatusUnauthorized, "")
	hn.h.Changes = nil
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, soloPath, nil), "changes_unavailable", http.StatusServiceUnavailable, "")
}
