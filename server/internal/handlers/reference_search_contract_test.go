package handlers_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
)

var updateReferenceSearchContract = flag.Bool("update-reference-search-contract", false, "write the reference search contract fixture")

func TestReferenceSearchHTTPContract(t *testing.T) {
	plugintest.Requires(t, "reference")
	h, _ := referenceHarness(t)
	current := models.SoloSession{ID: "current", UserID: "admin", Title: "Current session", Status: models.SoloStatusClosed}
	current.Repos = []models.SessionRepo{{RepoURL: "https://github.com/acme/web.git"}}
	if err := h.db.Create(&current).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.db.Create(&workflowtest.Definition{ID: "reference-wf", Name: "Reference workflow", Version: 1, PublishedVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	seedDialogueRun(h, "reference-run")

	const session = "/api/solo/sessions/current/references/search"
	const launch = "/api/solo/references/search"
	const workflow = "/api/workflows/reference-wf/references/search"
	const run = "/api/runs/reference-run/nodes/react/references/search"
	const query = "?lane=solo&q=%E7%99%BB%E5%BD%95"
	const publicPreview = "/public/approvals/app/references/search?lane=github"
	anonymous := map[string]string{}
	sameOrigin := map[string]string{headerShareRequest: "1", "Origin": "http://" + publicHost}
	cases := []struct {
		name          string
		path          string
		status        int
		publicHeaders map[string]string
	}{
		{"session_search", session + query, http.StatusOK, nil},
		{"session_page", session + query + "&page=2", http.StatusOK, nil},
		{"unknown_lane", session + "?lane=unknown", http.StatusBadRequest, nil},
		{"other_users_session", "/api/solo/sessions/bobs/references/search" + query, http.StatusNotFound, nil},
		{"empty_artifacts", session + "?lane=artifact&q=absent", http.StatusOK, nil},
		{"github_issue_search", session + "?lane=github&kind=github_issue&q=fixture&state=open", http.StatusOK, nil},
		{"github_pull_search", session + "?lane=github&kind=github_pr&q=fixture&state=all", http.StatusOK, nil},
		{"github_discussion_search", session + "?lane=discussion&q=fixture", http.StatusOK, nil},
		{"launch_search", launch + query + "&agent=Draft", http.StatusOK, nil},
		{"launch_unknown_project", launch + "?lane=github&projects=absent", http.StatusNotFound, nil},
		{"workflow_search", workflow + query, http.StatusOK, nil},
		{"workflow_search_no_repository", workflow + "?lane=github&q=fixture", http.StatusOK, nil},
		{"run_search", run + query, http.StatusOK, nil},
		{"run_node_missing", "/api/runs/reference-run/nodes/absent/references/search" + query, http.StatusNotFound, nil},
		{"embed_session_unauthorized", "/embed-api/solo/current/references/search" + query, http.StatusUnauthorized, anonymous},
		{"embed_run_unauthorized", "/embed-api/runs/reference-run/nodes/react/references/search" + query, http.StatusUnauthorized, anonymous},
		{"public_preview_csrf", publicPreview, http.StatusForbidden, anonymous},
		{"public_preview_no_share", publicPreview, http.StatusGone, sameOrigin},
	}

	responses := make(map[string]any, len(cases))
	for _, tc := range cases {
		var response *httptest.ResponseRecorder
		if tc.publicHeaders != nil {
			response = h.doEmbed(http.MethodGet, tc.path, nil, tc.publicHeaders)
		} else {
			response = h.do(http.MethodGet, tc.path, nil)
		}
		if response.Code != tc.status || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatalf("%s: HTTP %d (%s): %s", tc.name, response.Code, response.Header().Get("Content-Type"), response.Body)
		}
		var body any
		decoder := json.NewDecoder(response.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		responses[tc.name] = body
	}
	got, err := json.MarshalIndent(responses, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')

	const fixture = "testdata/reference_search_http_contract.json"
	if *updateReferenceSearchContract {
		if err := os.WriteFile(fixture, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("reference search HTTP responses differ from the baseline\n%s", got)
	}
}
