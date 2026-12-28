package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	projectlifecycle "github.com/cocofhu/grasp/plugins/projects/lifecycle"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/repositories/repositorytest"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
)

func TestM4RepositoryHTTPContract(t *testing.T) {
	hn := newHarness(t)
	removal := projectlifecycle.NewRepositoryLifecycle(hn.db, repositories.NewRows(hn.db), projects.NewRepositoryReferences(hn.db))
	repositories := repositories.New(hn.db, nil, removal)
	hn.routes.Projects.Repositories = repositories
	hn.r = hn.routes.Router(hn.h, nil)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/repositories"
	const recent = "repository-recent"
	const other = "repository-other"
	const missing = "/api/repositories/missing"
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
	for _, row := range []repositorytest.Row{
		{ID: recent, Name: "Recently used", RepoURL: "https://example.com/recent.git", LastUsedAt: &usedAt, CreatedAt: mark, UpdatedAt: mark},
		{ID: other, Name: "Updated", RepoURL: "https://example.com/updated.git", CreatedAt: mark, UpdatedAt: mark.Add(time.Hour)},
		{ID: "repository-earlier", Name: "Earlier", RepoURL: "https://example.com/earlier.git", CreatedAt: mark, UpdatedAt: mark},
	} {
		if err := repositorytest.Create(hn.db, &row); err != nil {
			t.Fatal(err)
		}
	}
	contract.request("sorted_repositories", http.MethodGet, path, nil, http.StatusOK)
	contract.request("duplicate_name", http.MethodPost, path, map[string]string{"name": "Recently used", "repoUrl": "https://example.com/other.git", "credentialId": "missing"}, http.StatusConflict)

	started := time.Now()
	created := contract.request("create", http.MethodPost, path, map[string]any{
		"name": " Sample ", "description": " clone only ", "repoUrl": "https://example.com/demo.git",
		"defaultBranch": " main ", "commitName": " Ada ", "commitEmail": " ada@example.com ",
	}, http.StatusOK).(map[string]any)
	createdID, _ := created["id"].(string)
	if _, err := uuid.Parse(createdID); err != nil {
		t.Fatalf("repository ID %q: %v", createdID, err)
	}
	item := path + "/" + createdID
	current := func() repositorytest.Row {
		t.Helper()
		var row repositorytest.Row
		if err := repositorytest.First(hn.db.Where("id = ?", createdID), &row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	stored := current()
	m4NormalizeRepository(t, created, stored, started)
	contract.request("bad_update_does_not_write", http.MethodPut, item, map[string]string{"name": "Sample", "repoUrl": "https://example.com/demo.git", "commitName": "<Ada>"}, http.StatusBadRequest)
	if got := current(); !reflect.DeepEqual(got, stored) {
		t.Fatalf("rejected update changed repository: %+v, was %+v", got, stored)
	}
	updated := contract.request("update", http.MethodPut, item, map[string]string{
		"name": " Sample ", "repoUrl": "git@example.com:org/other.git", "defaultBranch": "",
	}, http.StatusOK)
	stored = current()
	m4NormalizeRepository(t, updated, stored, started)
	detail := contract.request("updated_detail", http.MethodGet, item, nil, http.StatusOK).(map[string]any)
	m4NormalizeRepository(t, detail["repository"], stored, started)

	assertM4RepositoryRemoval(t, hn, contract, path, recent, other)

	events, err := hn.h.Audit.ListAllMatching(auditapi.Filter{Action: auditapi.AuditActionInstallationConfig}, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("repository audit: %+v, err %v", events, err)
	}
	for i, want := range []struct{ summary, id, name string }{{"delete repository", recent, ""}, {"update repository", createdID, "Sample"}, {"create repository", createdID, "Sample"}} {
		event := events[i]
		if event.Actor != "admin" || event.ResourceType != "repository" || event.ResourceID != want.id || event.Summary != want.summary || event.Payload["name"] != want.name {
			t.Fatalf("repository audit event %d = %+v, want %+v", i, event, want)
		}
	}
	if err := hn.db.Migrator().DropTable(&conversationschema.Conversation{}); err != nil {
		t.Fatal(err)
	}
	contract.request("activity_read_error", http.MethodGet, path+"/"+other, nil, http.StatusInternalServerError)
	hn.h.Conversation = nil
	contract.request("activity_unavailable", http.MethodGet, path+"/"+other, nil, http.StatusServiceUnavailable)
	hn.routes.Projects.Repositories = nil
	hn.r = hn.routes.Router(hn.h, nil)
	contract.request("service_unavailable", http.MethodGet, path, nil, http.StatusServiceUnavailable)
	contract.assertGolden("repository_m4_contract.json")
}

func assertM4RepositoryRemoval(t *testing.T, hn *harness, contract *m4HTTPContract, path, recent, other string) {
	t.Helper()
	frozen := reporef.SessionRepo{Position: 0, RepositoryID: recent, Name: "Recently used", RepoURL: "https://example.com/recent.git", RepoDirName: "recent", Branch: "pinned"}
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "repository-starting", UserID: "another", Status: sessionstate.Starting, Repos: []reporef.SessionRepo{frozen}},
		&conversationschema.Conversation{ID: "repository-running", UserID: "admin", Status: sessionstate.Running, Repos: []reporef.SessionRepo{frozen, frozen}},
		&conversationschema.Conversation{ID: "repository-closed", UserID: "admin", Status: sessionstate.Closed, Repos: []reporef.SessionRepo{frozen}},
		&conversationschema.Conversation{ID: "repository-other-running", UserID: "admin", Status: sessionstate.Running, Repos: []reporef.SessionRepo{{RepositoryID: other}}},
	)
	recentPath := path + "/" + recent
	active := contract.request("active_detail", http.MethodGet, recentPath, nil, http.StatusOK).(map[string]any)
	if active["activeSessions"] != json.Number("2") {
		t.Fatalf("activeSessions = %v", active["activeSessions"])
	}
	if err := hn.db.Exec(`CREATE TRIGGER reject_repository_deletion BEFORE DELETE ON repositories
		WHEN OLD.id = 'repository-recent' BEGIN SELECT RAISE(ABORT, 'fixture delete failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_delete", http.MethodDelete, recentPath, nil, http.StatusInternalServerError)
	contract.request("detail_after_rollback", http.MethodGet, recentPath, nil, http.StatusOK)
	if err := hn.db.Exec("DROP TRIGGER reject_repository_deletion").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("delete", http.MethodDelete, recentPath, nil, http.StatusOK)
	contract.request("deleted_detail", http.MethodGet, recentPath, nil, http.StatusNotFound)
	var conversation conversationschema.Conversation
	if err := hn.db.First(&conversation, "id = ?", "repository-starting").Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(conversation.Repos, []reporef.SessionRepo{frozen}) {
		t.Fatalf("frozen Conversation repositories changed: %+v", conversation.Repos)
	}
}

func m4NormalizeRepository(t *testing.T, body any, row repositorytest.Row, started time.Time) {
	t.Helper()
	fields := body.(map[string]any)
	if fields["id"] != row.ID || fields["createdBy"] != row.CreatedBy {
		t.Fatalf("repository identity differs from persisted value: %#v, %+v", fields, row)
	}
	now := time.Now()
	m4HTTPRequestTime(t, fields, "createdAt", row.CreatedAt, started, now)
	m4HTTPRequestTime(t, fields, "updatedAt", row.UpdatedAt, started, now)
	fields["id"] = "<created-repository-id>"
}
