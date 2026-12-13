package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"

	"github.com/cocofhu/grasp/internal/history"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/project/projecttest"
)

type githubQueries struct {
	mu      sync.Mutex
	queries []string
}

func (g *githubQueries) last() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.queries) == 0 {
		return ""
	}
	return g.queries[len(g.queries)-1]
}

func referenceHarness(t *testing.T) (*harness, *githubQueries) {
	t.Helper()
	hn := newHarness(t)
	solo := solosession.NewSoloService(hn.db, nil, hn.h.Agents, project.New(hn.db, nil, nil))
	hn.useReferences(t, solo)
	gh := &githubQueries{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("q"); q != "" {
			gh.mu.Lock()
			gh.queries = append(gh.queries, q)
			gh.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":0,"incomplete_results":false,"items":[]}`))
	}))
	t.Cleanup(srv.Close)
	solo.SetGitHubAPIForTest(srv.URL, srv.Client())
	hn.h.Solo = solo
	for _, row := range []models.SoloSession{
		{ID: "mine", UserID: "admin", Title: "登录重构", Status: models.SoloStatusClosed},
		{ID: "bobs", UserID: "bob", Title: "登录 bob", Status: models.SoloStatusClosed},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return hn, gh
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var failure map[string]any
	_ = json.Unmarshal(body, &failure)
	code, _ := failure["code"].(string)
	return code
}

func TestArtifactReferenceReadsOnlyTheAttachedRevision(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn, _ := referenceHarness(t)
	for _, id := range []string{"source", "destination", "unrelated"} {
		if err := hn.db.Create(&models.Run{ID: id, Status: "running", Title: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	file, err := hn.h.Arts.SaveFile(ctx, "source", "writer", "design.md", "", strings.NewReader("first version"))
	if err != nil {
		t.Fatal(err)
	}
	list := hn.do(http.MethodGet, "/api/solo/sessions/mine/references/search?lane=artifact&q=design", nil)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"target":"`+file.ID+`"`) ||
		!strings.Contains(list.Body.String(), `"total":1`) || strings.Contains(list.Body.String(), "first version") {
		t.Fatalf("artifact picker: %d %s", list.Code, list.Body)
	}
	refs, err := hn.h.Solo.PrepareScopedReferences(ctx, solosession.ReferenceScope("admin", "", nil), []solosession.ReferenceInput{
		{Kind: string(models.ReferenceKindArtifact), Target: file.ID},
	})
	if err != nil || len(refs) != 1 || refs[0].Anchor != "1" {
		t.Fatalf("prepared references: %+v %v", refs, err)
	}
	if _, err := hn.h.Arts.SaveFile(ctx, "source", "writer", "design.md", "", strings.NewReader("second version")); err != nil {
		t.Fatal(err)
	}
	refs = hn.soloService().PinRunReferences("destination", "reader", "admin", refs)
	conversations := history.New(hn.db, nil)
	hn.useReferences(t, conversations)
	hn.host.SetConversationHistoryProvider(conversations)
	auth := map[string]string{"Authorization": "Bearer " + runToken(t, hn, "destination")}
	base := "/mcp/runs/destination"
	read := hn.doEmbed(http.MethodPost, base, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "read_reference", "arguments": map[string]any{"ref": refs[0].ID}},
	}, auth)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "first version") || !strings.Contains(read.Body.String(), "/references/"+refs[0].ID) ||
		strings.Contains(read.Body.String(), "second version") {
		t.Fatalf("read_reference: %d %s", read.Code, read.Body)
	}
	download := hn.doEmbed(http.MethodGet, base+"/references/"+refs[0].ID, nil, auth)
	if download.Code != http.StatusOK || download.Body.String() != "first version" {
		t.Fatalf("download: %d %s", download.Code, download.Body)
	}
	byteRange := hn.doEmbed(http.MethodGet, base+"/references/"+refs[0].ID, nil, map[string]string{
		"Authorization": auth["Authorization"], "Range": "bytes=0-4",
	})
	if byteRange.Code != http.StatusPartialContent || byteRange.Body.String() != "first" ||
		byteRange.Header().Get("Content-Range") != "bytes 0-4/13" ||
		byteRange.Header().Get("Content-Disposition") != "attachment; filename=design.md" ||
		byteRange.Header().Get("Content-Type") != "text/markdown" ||
		byteRange.Header().Get("ETag") == "" || byteRange.Header().Get("ETag") != download.Header().Get("ETag") {
		t.Fatalf("reference range: %d %s %v", byteRange.Code, byteRange.Body, byteRange.Header())
	}
	if res := hn.doEmbed(http.MethodGet, base+"/references/"+file.ID, nil, auth); res.Code != http.StatusNotFound {
		t.Fatalf("raw artifact ID accepted: %d", res.Code)
	}
	if res := hn.doEmbed(http.MethodGet, base+"/references/"+refs[0].ID, nil, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("missing token accepted: %d", res.Code)
	} else {
		requireArtifactContract(t, res, "mcp_missing_token", http.StatusUnauthorized)
	}
	otherAuth := map[string]string{"Authorization": "Bearer " + runToken(t, hn, "unrelated")}
	if res := hn.doEmbed(http.MethodGet, "/mcp/runs/unrelated/references/"+refs[0].ID, nil, otherAuth); res.Code != http.StatusNotFound {
		t.Fatalf("unrelated run resolved the reference: %d", res.Code)
	} else {
		requireArtifactContract(t, res, "file_missing_revision", http.StatusNotFound)
	}
}

func TestArtifactReferencePinsARequestedRevision(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn, _ := referenceHarness(t)
	for _, id := range []string{"source", "destination"} {
		if err := hn.db.Create(&models.Run{ID: id, Status: "running", Title: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	var fileID string
	for _, body := range []string{"first version", "second version", "third version"} {
		file, err := hn.h.Arts.SaveFile(ctx, "source", "writer", "design.md", "", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		fileID = file.ID
	}
	scope := solosession.ReferenceScope("admin", "", nil)
	for _, tc := range []struct {
		revision int
		anchor   string
	}{{0, "3"}, {3, "3"}, {1, "1"}} {
		refs, err := hn.h.Solo.PrepareScopedReferences(ctx, scope, []solosession.ReferenceInput{{Kind: string(models.ReferenceKindArtifact), Target: fileID, Revision: tc.revision}})
		if err != nil || len(refs) != 1 || refs[0].Anchor != tc.anchor {
			t.Fatalf("revision %d: %+v %v", tc.revision, refs, err)
		}
	}
	for _, tc := range []struct {
		revision int
		code     apperr.Code
	}{{9, "reference_revision_not_found"}, {-1, "reference_revision_invalid"}} {
		_, err := hn.h.Solo.PrepareScopedReferences(ctx, scope, []solosession.ReferenceInput{{Kind: string(models.ReferenceKindArtifact), Target: fileID, Revision: tc.revision}})
		var se *solosession.SoloError
		if !errors.As(err, &se) || se.Code != tc.code {
			t.Fatalf("revision %d: %v", tc.revision, err)
		}
	}

	refs, err := hn.h.Solo.PrepareScopedReferences(ctx, scope, []solosession.ReferenceInput{{Kind: string(models.ReferenceKindArtifact), Target: fileID, Revision: 1}})
	if err != nil {
		t.Fatal(err)
	}
	refs = hn.soloService().PinRunReferences("destination", "reader", "admin", refs)
	conversations := history.New(hn.db, nil)
	hn.useReferences(t, conversations)
	hn.host.SetConversationHistoryProvider(conversations)
	auth := map[string]string{"Authorization": "Bearer " + runToken(t, hn, "destination")}
	read := hn.doEmbed(http.MethodPost, "/mcp/runs/destination", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "read_reference", "arguments": map[string]any{"ref": refs[0].ID}},
	}, auth)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "first version") || strings.Contains(read.Body.String(), "third version") {
		t.Fatalf("read_reference: %d %s", read.Code, read.Body)
	}
}

func TestWorkflowReferenceSearchAndLaunch(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn, gh := referenceHarness(t)
	if err := projecttest.Create(hn.db, &projecttest.Row{ID: "p-web", Name: "web", RepoURL: "https://github.com/acme/web.git"}); err != nil {
		t.Fatal(err)
	}
	hn.db.Create(&workflowtest.Definition{ID: "wf-ref", Name: "ref", Version: 1, PublishedVersion: 1, Defaults: &models.WorkflowDefaults{Repos: []models.RepoChoice{{ProjectID: "p-web"}}}, Graph: models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{ID: "e1", Source: "in", Target: "out"}},
	}})
	hn.db.Create(&workflowtest.Definition{ID: "wf-bare", Name: "bare", Version: 1, PublishedVersion: 1})

	res := hn.do(http.MethodGet, "/api/workflows/wf-ref/references/search?lane=solo", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"target":"mine"`) || strings.Contains(res.Body.String(), `"target":"bobs"`) {
		t.Fatalf("solo lane: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodGet, "/api/workflows/wf-ref/references/search?lane=github&q=bug", nil); res.Code != http.StatusOK {
		t.Fatalf("github lane: %d %s", res.Code, res.Body)
	}
	if q := gh.last(); !strings.Contains(q, "repo:acme/web") {
		t.Fatalf("github scoped to workflow repos: %q", q)
	}
	res = hn.do(http.MethodGet, "/api/workflows/wf-bare/references/search?lane=github&q=bug", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"source":"none"`) {
		t.Fatalf("no repos: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodGet, "/api/workflows/missing/references/search?lane=solo", nil); res.Code != http.StatusNotFound {
		t.Fatalf("unknown workflow: %d", res.Code)
	}

	var before int64
	hn.db.Model(&models.Run{}).Count(&before)
	res = hn.do(http.MethodPost, "/api/workflows/wf-ref/runs", map[string]any{
		"firstMessage": map[string]any{"text": "看看", "references": []map[string]string{{"kind": "solo", "target": "bobs"}}},
	})
	if res.Code != http.StatusNotFound || errorCode(t, res.Body.Bytes()) != "reference_session_not_found" {
		t.Fatalf("foreign reference: %d %s", res.Code, res.Body)
	}
	var after int64
	hn.db.Model(&models.Run{}).Count(&after)
	if after != before {
		t.Fatal("a rejected reference created a run")
	}
	res = hn.do(http.MethodPost, "/api/workflows/wf-ref/runs", map[string]any{
		"firstMessage": map[string]any{"references": []map[string]string{{"kind": "solo", "target": "mine"}}},
	})
	if res.Code != http.StatusOK {
		t.Fatalf("start with reference: %d %s", res.Code, res.Body)
	}
	var started struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &started)
	var run models.Run
	if err := hn.db.First(&run, "id = ?", started.ID).Error; err != nil {
		t.Fatal(err)
	}
	if run.Title != "@登录重构" || run.FirstMessage == nil || run.FirstMessage.ReferenceUser != "admin" ||
		len(run.FirstMessage.References) != 1 || run.FirstMessage.References[0].Target != "mine" {
		t.Fatalf("stored run: %q %+v", run.Title, run.FirstMessage)
	}
}

func TestRunNodeReferenceSearchAndReply(t *testing.T) {
	plugintest.Requires(t, "reference")
	hn, gh := referenceHarness(t)
	runID := "run-refs"
	seedSessionReferenceRun(t, hn, runID)
	if err := hn.db.Model(&models.Run{ID: runID}).Select("Repos").Updates(&models.Run{Repos: []models.SessionRepo{{RepoURL: "https://github.com/acme/api.git", RepoDirName: "api"}}}).Error; err != nil {
		t.Fatal(err)
	}

	if res := hn.do(http.MethodGet, "/api/runs/"+runID+"/nodes/react/references/search?lane=github&q=bug", nil); res.Code != http.StatusOK {
		t.Fatalf("github lane: %d %s", res.Code, res.Body)
	}
	if q := gh.last(); !strings.Contains(q, "repo:acme/api") {
		t.Fatalf("github scoped to run repos: %q", q)
	}
	res := hn.do(http.MethodGet, "/api/runs/"+runID+"/nodes/react/references/search?lane=solo&q="+url.QueryEscape("登录"), nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"target":"mine"`) || strings.Contains(res.Body.String(), `"target":"bobs"`) {
		t.Fatalf("solo lane: %d %s", res.Code, res.Body)
	}
	for _, path := range []string{"/api/runs/missing/nodes/react/references/search?lane=solo", "/api/runs/" + runID + "/nodes/nope/references/search?lane=solo"} {
		if res := hn.do(http.MethodGet, path, nil); res.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, res.Code)
		}
	}

	res = hn.do(http.MethodPost, "/api/runs/"+runID+"/nodes/react/reply", map[string]any{"text": "x", "references": []map[string]string{{"kind": "solo", "target": "bobs"}}})
	if res.Code != http.StatusNotFound || errorCode(t, res.Body.Bytes()) != "reference_session_not_found" {
		t.Fatalf("foreign reference on reply: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodPost, "/api/runs/"+runID+"/nodes/react/reply", map[string]any{"text": "x", "references": []map[string]string{{"kind": "jira", "target": "x"}}}); res.Code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d %s", res.Code, res.Body)
	}
}

func seedSessionReferenceRun(t *testing.T, h *harness, runID string) {
	t.Helper()
	visit := models.StateRun{RunID: runID, NodeID: "react", Iteration: 1, Status: models.NodeRunStatusWaitingHuman}
	if err := h.db.Create(&visit).Error; err != nil {
		t.Fatal(err)
	}
	run := models.Run{ID: runID, Status: models.RunStatusWaitingHuman, ExecutionVersion: models.RunExecutionSession, SessionID: "session-" + runID,
		Graph:       models.Graph{Nodes: []models.Node{{ID: "react", Type: models.NodeTypeAgent, Caps: testClarifyCaps}}},
		SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: visit.NodeID, VisitID: visit.ID, AgentReady: true}}
	if err := h.db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
}
