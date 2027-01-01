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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/plugintest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
	changesroutes "github.com/cocofhu/grasp/plugins/workspace-changes/routes"
)

const changesPrivateCache = "private, no-store"

type changesProject struct{ *harness }

func (p changesProject) WorkspaceAccess() (func(id, user string) (conversationapi.SessionRecord, error), changesapi.Workspaces) {
	return p.h.Conversation.SessionRecord, p.sandboxService()
}

func (p changesProject) mount(reader changesapi.Reader) {
	r := gin.New()
	group := r.Group("/api/conversations/:id", p.h.Auth.APIMiddleware())
	changesroutes.Mount(mount.Groups{Conversation: group}, p.h, changesroutes.Inputs{Project: p, Reader: reader})
	p.r = r
}

func requireWorkspaceChangesContract(t *testing.T, resp *httptest.ResponseRecorder, sample string, status int, cache string, workspace ...string) {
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
	if sample == "conversation_ready" {
		want["snapshot"].(map[string]any)["workspace"] = workspace[0]
	}
	if !ok || !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s: got %#v, want %#v", sample, actual, want)
	}
}

func seedWorkspaceChangesContractRows(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		var err error
		switch row := row.(type) {
		case *changestest.Baseline:
			err = changestest.CreateBaseline(hn.db, row)
		case *changestest.Snapshot:
			err = changestest.CreateSnapshot(hn.db, row)
		case *changestest.Content:
			err = changestest.CreateContent(hn.db, row)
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
func workspaceChangesExportsBaseline(t *testing.T, input io.Reader) bool {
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
		Operation    string           `json:"operation"`
		Repositories []worktree.Query `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	if req.Operation == "export-tree" && len(req.Repositories) == 1 && req.Repositories[0] == (worktree.Query{Directory: "repository", From: "base-tree"}) {
		return true
	}
	if req.Operation != "capture" || len(req.Repositories) != 1 || req.Repositories[0] != (worktree.Query{Directory: "repository"}) {
		t.Fatalf("unexpected refresh capture request: %+v", req)
	}
	return false
}

func seedWorkspaceChangesHTTPContract(t *testing.T, hn *harness) projectapi.Project {
	t.Helper()
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	repos := []reporef.SessionRepo{{Name: "Repository", RepoDirName: "repository"}}
	trees := map[string]changestest.Tree{"repository": {Ref: "base-tree", Head: "base-head", Branch: "main"}}
	created, err := projects.New(hn.db, nil, nil, nil).CreateProject(t.Context(), "admin", projectapi.ProjectInput{RequestID: uuid.NewString(), Name: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	project := created.ID
	conversationSandbox := sandboxschema.Sandbox{Name: sandboxtest.LocalID("conversation-checkout"), ProjectID: project, ProjectOwner: "admin", Status: sandboxstate.SandboxStatusRunning, CreatedAt: stamp, UpdatedAt: stamp}
	seedWorkspaceChangesContractRows(t, hn, &conversationSandbox)
	seedWorkspaceChangesContractRows(t, hn,
		&conversationschema.Conversation{ID: "changes-conversation", UserID: "admin", ProjectID: project, SpaceID: created.DefaultSpaceID, SandboxID: conversationSandbox.ID, Repos: repos, Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "sibling", UserID: "admin", ProjectID: project, SpaceID: created.DefaultSpaceID, SandboxID: conversationSandbox.ID, Repos: repos, Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "child", UserID: "admin", ProjectID: project, SpaceID: "linked", WorkDir: ".grasp-spaces/linked", SandboxID: conversationSandbox.ID, Repos: repos, Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "empty", UserID: "admin", ProjectID: project, SpaceID: "empty", Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "changes-hidden", UserID: "other-account", ProjectID: "other", SpaceID: "other", Repos: repos, Status: sessionstate.Running},
		&changestest.Baseline{SpaceID: created.DefaultSpaceID, Trees: trees},
	)
	hn.fg.Seed(conversationSandbox.Name)

	linesAdded, linesDeleted := 2, 0
	repository := changestest.Repository{
		Name: "Repository", Directory: "repository", Branch: "topic", BaseBranch: "main",
		BaseSHA: "base-head", HeadSHA: "new-head", From: "base-tree", To: "new-tree",
		Added: linesAdded, Deleted: linesDeleted, FileCount: 2,
		Files: []changestest.Path{
			{ID: "changed-text", Path: "docs/after.md", PreviousPath: "docs/before.md", Status: worktree.WorkspaceChangeStatusRenamed,
				Added: &linesAdded, Deleted: &linesDeleted, HasPatch: true, HasBefore: true, HasAfter: true},
			{ID: "changed-binary", Path: "assets/binary.dat", Status: worktree.WorkspaceChangeStatusModified},
		},
	}
	conversation := changestest.Snapshot{
		ID: "conversation-current", SpaceID: created.DefaultSpaceID,
		Workspace: created.DefaultSpaceID, CapturedAt: stamp, Repos: []changestest.Repository{repository},
	}
	seedWorkspaceChangesContractRows(t, hn, &conversation,
		&changestest.Content{SnapshotID: conversation.ID, FileID: "changed-text", Patch: []byte("@@ -0,0 +1 @@\n+conversation\n"), After: []byte("conversation\n")},
	)
	return created
}

func TestWorkspaceChangesHTTPContracts(t *testing.T) {
	plugintest.Requires(t, "workspace-changes")
	hn := newHarness(t)
	module := changestest.NewModule(hn.db, projects.LockSpace)
	changesProject{hn}.mount(module.Reader())
	hn.sandboxService().SetWorkspaceChanges(module.Resident())
	created := seedWorkspaceChangesHTTPContract(t, hn)

	captures, exports := 0, 0
	captureFailed := false
	t.Cleanup(hn.fg.Commands.Set(func(_ context.Context, command string, input io.Reader) ([]byte, error) {
		if !strings.Contains(command, "python3") {
			t.Fatalf("unexpected sandbox command: %s", command)
		}
		if workspaceChangesExportsBaseline(t, input) {
			exports++
			return []byte("baseline-pack"), nil
		}
		captures++
		if captureFailed {
			return nil, errors.New("fixture Git capture failed")
		}
		return []byte(`[{"ref":"new-tree","head":"new-head","branch":"topic"}]`), nil
	}))

	const siblingPath = "/api/conversations/sibling/changes"
	const conversationPath = "/api/conversations/changes-conversation/changes"
	const hiddenPath = "/api/conversations/changes-hidden/changes"
	for _, tc := range []struct {
		sample, method, path string
		status               int
	}{
		{"conversation_ready", http.MethodGet, siblingPath, http.StatusOK},
		{"conversation_ready", http.MethodPost, siblingPath + "/refresh", http.StatusOK},
		{"no_repositories", http.MethodGet, "/api/conversations/empty/changes", http.StatusOK},
		{"empty_file", http.MethodGet, siblingPath + "/conversation-current/files/changed-binary", http.StatusOK},
		{"change_not_found", http.MethodGet, "/api/conversations/child/changes/conversation-current/files/changed-text", http.StatusNotFound},
		{"refresh_blocked", http.MethodGet, siblingPath + "?scope=turn&turnId=user-1", http.StatusConflict},
		{"conversation_ready", http.MethodGet, conversationPath, http.StatusOK},
		{"conversation_ready", http.MethodPost, conversationPath + "/refresh", http.StatusOK},
		{"conversation_file", http.MethodGet, conversationPath + "/conversation-current/files/changed-text", http.StatusOK},
		{"change_not_found", http.MethodGet, conversationPath + "/run-snapshot/files/changed-text", http.StatusNotFound},
		{"refresh_blocked", http.MethodPost, conversationPath + "/refresh?workspace=run-checkout", http.StatusConflict},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			requireWorkspaceChangesContract(t, hn.do(tc.method, tc.path, nil), tc.sample, tc.status, changesPrivateCache, created.DefaultSpaceID)
		})
	}
	if exports != 1 {
		t.Fatalf("baseline exports = %d, want one shared pack for both refreshes", exports)
	}
	if captures != 2 {
		t.Fatalf("capture requests = %d, want one for each successful refresh", captures)
	}
	captureFailed = true
	requireWorkspaceChangesContract(t, hn.do(http.MethodPost, siblingPath+"/refresh", nil), "changes_unavailable", http.StatusServiceUnavailable, changesPrivateCache)
	if captures != 3 {
		t.Fatalf("capture requests = %d after the failed refresh, want 3", captures)
	}
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, hiddenPath, nil), "session_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.do(http.MethodPost, hiddenPath+"/refresh", nil), "session_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, hiddenPath+"/conversation-history/files/changed-text", nil), "session_not_found", http.StatusNotFound, "")
	requireWorkspaceChangesContract(t, hn.doWithCookie(http.MethodGet, siblingPath, nil, ""), "session_required", http.StatusUnauthorized, "")
	changesProject{hn}.mount(nil)
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, conversationPath, nil), "changes_unavailable", http.StatusServiceUnavailable, "")
}

func TestWorkspaceChangesWorktreeScope(t *testing.T) {
	plugintest.Requires(t, "workspace-changes")
	hn := newHarness(t)
	module := changestest.NewModule(hn.db, projects.LockSpace)
	changesProject{hn}.mount(module.Reader())
	resident := module.Resident()
	bind := resident.Bind
	var opened []string
	resident.Bind = func(guest capture.Guest) changesapi.Capture {
		opened = append(opened, guest.WorkspacePath())
		return bind(guest)
	}
	hn.sandboxService().SetWorkspaceChanges(resident)
	shared := seedWorkspaceChangesHTTPContract(t, hn).DefaultSpaceID
	seedWorkspaceChangesContractRows(t, hn,
		&changestest.Snapshot{ID: "worktree", SpaceID: "linked", Workspace: "linked",
			Repos: []changestest.Repository{{Files: []changestest.Path{{ID: "changed-text", HasAfter: true}}}}},
		&changestest.Content{SnapshotID: "worktree", FileID: "changed-text", After: []byte("only in the worktree")},
	)
	const child = "/api/conversations/child/changes"
	const parent = "/api/conversations/sibling/changes"
	const file = "/worktree/files/changed-text"
	checkView := func(method, path string, own bool) {
		t.Helper()
		resp := hn.do(method, path, nil)
		var view struct {
			Snapshot   *changesapi.Snapshot
			CanRefresh *bool
		}
		if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &view) != nil ||
			view.CanRefresh == nil || *view.CanRefresh != own || (view.Snapshot != nil) != own {
			t.Fatalf("%s %s: %d %s", method, path, resp.Code, resp.Body)
		}
		if own && (view.Snapshot.ID != "worktree" || view.Snapshot.Workspace != "linked") {
			t.Fatalf("wrong worktree: %s", resp.Body)
		}
	}
	checkView(http.MethodGet, child, true)
	checkView(http.MethodPost, child+"/refresh?workspace=linked", true)
	resp := hn.do(http.MethodGet, child+file, nil)
	if resp.Code != http.StatusOK || resp.Body.String() != `{"after":"only in the worktree"}` {
		t.Fatalf("worktree file: %d %s", resp.Code, resp.Body)
	}
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, parent+file, nil), "change_not_found", http.StatusNotFound, changesPrivateCache)
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, parent, nil), "conversation_ready", http.StatusOK, changesPrivateCache, shared)
	for _, tc := range []struct{ path, other string }{{child, shared}, {parent, "linked"}} {
		checkView(http.MethodGet, tc.path+"?workspace="+tc.other, false)
		requireWorkspaceChangesContract(t, hn.do(http.MethodPost, tc.path+"/refresh?workspace="+tc.other, nil), "refresh_blocked", http.StatusConflict, changesPrivateCache)
	}
	if len(opened) != 1 || opened[0] != "/root/workspace/.grasp-spaces/linked" {
		t.Fatalf("only the explicit worktree refresh should attach: %v", opened)
	}
}

func TestRetainedWorkspaceHistoryReadsSnapshotsWithoutRefresh(t *testing.T) {
	plugintest.Requires(t, "workspace-changes")
	hn := newHarness(t)
	module := changestest.NewModule(hn.db, projects.LockSpace)
	changesProject{hn}.mount(module.Reader())
	hn.sandboxService().SetWorkspaceChanges(module.Resident())
	service := hn.conversationService()
	created := seedWorkspaceChangesHTTPContract(t, hn)
	const path = "/api/conversations/changes-conversation/changes"
	const file = "/conversation-current/files/changed-text"
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, path, nil), "conversation_ready", http.StatusOK, changesPrivateCache, created.DefaultSpaceID)
	if err := hn.db.Model(&conversationschema.Conversation{}).Where("space_id = ?", created.DefaultSpaceID).
		Update("status", sessionstate.Closed).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.RetireWorkspaceSessions(t.Context(), "admin", created.ID, projectapi.RemovalScope{SpaceIDs: []string{created.DefaultSpaceID}}, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hn.fg.Commands.Set(func(context.Context, string, io.Reader) ([]byte, error) {
		t.Error("retained history tried to contact a guest")
		return nil, errors.New("unexpected live request")
	}))
	resp := hn.do(http.MethodGet, path, nil)
	var view struct {
		CanRefresh *bool               `json:"canRefresh"`
		Snapshot   struct{ ID string } `json:"snapshot"`
	}
	if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &view) != nil ||
		view.CanRefresh == nil || *view.CanRefresh || view.Snapshot.ID != "conversation-current" {
		t.Fatalf("invalid archived list: %d %s", resp.Code, resp.Body.String())
	}
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, path+file, nil), "conversation_file", http.StatusOK, changesPrivateCache)
	requireWorkspaceChangesContract(t, hn.do(http.MethodPost, path+"/refresh", nil), "refresh_blocked", http.StatusConflict, changesPrivateCache)
	requireWorkspaceChangesContract(t, hn.do(http.MethodGet, "/api/conversations/changes-hidden/changes"+file, nil), "session_not_found", http.StatusNotFound, "")
}
