package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/workflow"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/project/projecttest"
	"github.com/google/uuid"
)

func TestM4ProjectHTTPContract(t *testing.T) {
	hn := newHarness(t)
	removal := lifecycle.NewProjectRemoval(hn.db, project.NewRowDeletion(hn.db), workflow.NewProjectDefaultsCleaner(hn.db))
	projects := project.New(hn.db, nil, removal)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, projects)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/projects"
	const recent = "project-recent"
	const other = "project-other"
	const missing = "/api/projects/missing"
	mark := time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC)

	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSite := httptest.NewRecorder()
	hn.r.ServeHTTP(crossSite, req)
	contract.record("cross_site", crossSite, http.StatusForbidden)
	contract.request("empty", http.MethodGet, path, nil, http.StatusOK)
	contract.request("missing_detail", http.MethodGet, missing, nil, http.StatusNotFound)
	contract.request("missing_delete", http.MethodDelete, missing, nil, http.StatusNotFound)
	contract.request("missing_update_precedes_validation", http.MethodPut, missing, map[string]string{}, http.StatusNotFound)
	contract.request("malformed_create", http.MethodPost, path, 1, http.StatusBadRequest)
	contract.request("missing_name", http.MethodPost, path, map[string]string{"repoUrl": "https://example.com/a.git"}, http.StatusBadRequest)
	contract.request("bad_url", http.MethodPost, path, map[string]string{"name": "Bad", "repoUrl": "not-a-url"}, http.StatusBadRequest)
	contract.request("bad_branch", http.MethodPost, path, map[string]string{"name": "Bad", "repoUrl": "https://example.com/a.git", "defaultBranch": "two words"}, http.StatusBadRequest)
	contract.request("bad_directory", http.MethodPost, path, map[string]string{"name": "Bad", "repoUrl": "https://example.com/a.git", "repoDirName": "bad/directory"}, http.StatusBadRequest)
	contract.request("bad_author", http.MethodPost, path, map[string]string{"name": "Bad", "repoUrl": "https://example.com/a.git", "commitEmail": "no-at-sign"}, http.StatusBadRequest)
	contract.request("credential_unavailable", http.MethodPost, path, map[string]string{"name": "Bad", "repoUrl": "https://example.com/a.git", "credentialId": "missing"}, http.StatusServiceUnavailable)
	contract.request("empty_after_rejected_writes", http.MethodGet, path, nil, http.StatusOK)

	usedAt := mark.Add(2 * time.Hour)
	for _, row := range []projecttest.Row{
		{ID: recent, Name: "Recently used", RepoURL: "https://example.com/recent.git", LastUsedAt: &usedAt, CreatedAt: mark, UpdatedAt: mark},
		{ID: other, Name: "Updated", RepoURL: "https://example.com/updated.git", CreatedAt: mark, UpdatedAt: mark.Add(time.Hour)},
		{ID: "project-earlier", Name: "Earlier", RepoURL: "https://example.com/earlier.git", CreatedAt: mark, UpdatedAt: mark},
	} {
		if err := projecttest.Create(hn.db, &row); err != nil {
			t.Fatal(err)
		}
	}
	contract.request("sorted_projects", http.MethodGet, path, nil, http.StatusOK)
	contract.request("duplicate_name", http.MethodPost, path, map[string]string{"name": "Recently used", "repoUrl": "https://example.com/other.git", "credentialId": "missing"}, http.StatusConflict)

	started := time.Now()
	created := contract.request("create", http.MethodPost, path, map[string]any{
		"name": " Sample ", "description": " clone only ", "repoUrl": "https://example.com/demo.git",
		"defaultBranch": " main ", "commitName": " Ada ", "commitEmail": " ada@example.com ",
		"gitCredentialId": "obsolete", "env": map[string]string{"OLD_FIELD": "ignored"},
	}, http.StatusOK).(map[string]any)
	createdID, _ := created["id"].(string)
	if _, err := uuid.Parse(createdID); err != nil {
		t.Fatalf("project ID %q: %v", createdID, err)
	}
	item := path + "/" + createdID
	current := func() projecttest.Row {
		t.Helper()
		var row projecttest.Row
		if err := projecttest.First(hn.db.Where("id = ?", createdID), &row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	stored := current()
	m4NormalizeProject(t, created, stored, started)
	contract.request("bad_update_does_not_write", http.MethodPut, item, map[string]string{"name": "Sample", "repoUrl": "https://example.com/demo.git", "commitName": "<Ada>"}, http.StatusBadRequest)
	if got := current(); !reflect.DeepEqual(got, stored) {
		t.Fatalf("rejected update changed project: %+v, was %+v", got, stored)
	}
	updated := contract.request("update", http.MethodPut, item, map[string]string{
		"name": " Sample ", "repoUrl": "git@example.com:org/other.git", "defaultBranch": "",
	}, http.StatusOK)
	stored = current()
	m4NormalizeProject(t, updated, stored, started)
	detail := contract.request("updated_detail", http.MethodGet, item, nil, http.StatusOK).(map[string]any)
	m4NormalizeProject(t, detail["project"], stored, started)

	assertM4ProjectRemoval(t, hn, contract, path, recent, other)

	events, err := hn.h.Audit.ListAllMatching(auditapi.Filter{Action: models.AuditActionWorkspaceConfig}, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("project audit: %+v, err %v", events, err)
	}
	for i, want := range []struct{ summary, id, name string }{{"delete project", recent, ""}, {"update project", createdID, "Sample"}, {"create project", createdID, "Sample"}} {
		event := events[i]
		if event.Actor != "admin" || event.ResourceType != "project" || event.ResourceID != want.id || event.Summary != want.summary || event.Payload["name"] != want.name {
			t.Fatalf("project audit event %d = %+v, want %+v", i, event, want)
		}
	}
	if err := hn.db.Migrator().DropTable(&models.SoloSession{}); err != nil {
		t.Fatal(err)
	}
	contract.request("ignore_activity_read_error", http.MethodGet, path+"/"+other, nil, http.StatusOK)
	hn.h.Solo = nil
	contract.request("service_unavailable", http.MethodGet, path, nil, http.StatusServiceUnavailable)
	contract.assertGolden("project_m4_contract.json")
}

func assertM4ProjectRemoval(t *testing.T, hn *harness, contract *m4HTTPContract, path, recent, other string) {
	t.Helper()
	frozen := models.SessionRepo{Position: 0, ProjectID: recent, Name: "Recently used", RepoURL: "https://example.com/recent.git", RepoDirName: "recent", Branch: "pinned"}
	variables := []models.WorkspaceVariable{{Name: "REGION", Type: models.VariableTypeString, Value: "west"}}
	defaults := &models.WorkflowDefaults{Variables: variables, Repos: []models.RepoChoice{{ProjectID: recent, Branch: "first"}, {ProjectID: other, Branch: "untouched"}, {ProjectID: recent, Branch: "again"}}}
	seedM4HTTPRows(t, hn,
		&workflowtest.Definition{ID: "project-workflow", Name: "Bound workflow", Defaults: defaults},
		&workflowtest.Definition{ID: "project-unrelated", Name: "Unbound workflow"},
		&models.Run{ID: "project-run", WorkflowID: "project-workflow", Status: models.RunStatusRunning, Repos: []models.SessionRepo{frozen}},
		&models.SoloSession{ID: "project-starting", UserID: "another", Status: models.SoloStatusStarting, Repos: []models.SessionRepo{frozen}},
		&models.SoloSession{ID: "project-running", UserID: "admin", Status: models.SoloStatusRunning, Repos: []models.SessionRepo{frozen, frozen}},
		&models.SoloSession{ID: "project-closed", UserID: "admin", Status: models.SoloStatusClosed, Repos: []models.SessionRepo{frozen}},
		&models.SoloSession{ID: "project-other-running", UserID: "admin", Status: models.SoloStatusRunning, Repos: []models.SessionRepo{{ProjectID: other}}},
	)
	recentPath := path + "/" + recent
	active := contract.request("active_detail", http.MethodGet, recentPath, nil, http.StatusOK).(map[string]any)
	if active["activeSessions"] != json.Number("2") {
		t.Fatalf("activeSessions = %v", active["activeSessions"])
	}
	readWorkflow := func(id string) workflowtest.Definition {
		t.Helper()
		var def workflowtest.Definition
		if err := hn.db.First(&def, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return def
	}
	if err := hn.db.Exec(`CREATE TRIGGER reject_project_deletion BEFORE DELETE ON projects
		WHEN OLD.id = 'project-recent' BEGIN SELECT RAISE(ABORT, 'fixture delete failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_delete", http.MethodDelete, recentPath, nil, http.StatusInternalServerError)
	contract.request("detail_after_rollback", http.MethodGet, recentPath, nil, http.StatusOK)
	if def := readWorkflow("project-workflow"); !reflect.DeepEqual(def.Defaults, defaults) {
		t.Fatalf("workflow defaults after rollback = %+v, want %+v", def.Defaults, defaults)
	}
	if err := hn.db.Exec("DROP TRIGGER reject_project_deletion").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("delete", http.MethodDelete, recentPath, nil, http.StatusOK)
	contract.request("deleted_detail", http.MethodGet, recentPath, nil, http.StatusNotFound)
	wantDefaults := &models.WorkflowDefaults{Variables: variables, Repos: []models.RepoChoice{{ProjectID: other, Branch: "untouched"}}}
	if def := readWorkflow("project-workflow"); !reflect.DeepEqual(def.Defaults, wantDefaults) {
		t.Fatalf("workflow defaults after delete = %+v, want %+v", def.Defaults, wantDefaults)
	}
	if def := readWorkflow("project-unrelated"); def.Defaults != nil {
		t.Fatalf("unrelated workflow defaults changed: %+v", def.Defaults)
	}
	var run models.Run
	var solo models.SoloSession
	if err := hn.db.First(&run, "id = ?", "project-run").Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.First(&solo, "id = ?", "project-starting").Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(run.Repos, []models.SessionRepo{frozen}) || !reflect.DeepEqual(solo.Repos, []models.SessionRepo{frozen}) {
		t.Fatalf("frozen Run/Solo repositories changed: %+v, %+v", run.Repos, solo.Repos)
	}
}

func m4NormalizeProject(t *testing.T, body any, row projecttest.Row, started time.Time) {
	t.Helper()
	fields := body.(map[string]any)
	if fields["id"] != row.ID || fields["createdBy"] != row.CreatedBy {
		t.Fatalf("project identity differs from persisted value: %#v, %+v", fields, row)
	}
	now := time.Now()
	m4HTTPRequestTime(t, fields, "createdAt", row.CreatedAt, started, now)
	m4HTTPRequestTime(t, fields, "updatedAt", row.UpdatedAt, started, now)
	fields["id"] = "<created-project-id>"
}
