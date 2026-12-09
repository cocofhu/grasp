package project_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"

	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
)

func projectErrCode(err error) apperr.Code {
	var se *apperr.Error
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

func TestProjectValidatesCredentialAndCommitAuthor(t *testing.T) {
	s := project.New(databasetest.TemporarySQLite(t), nil, nil)
	base := projectapi.Input{Name: "web", RepoURL: "https://github.com/team/web.git"}
	if _, err := s.Create(projectapi.Input{Name: "x", RepoURL: base.RepoURL, CredentialID: "gh"}, ""); projectErrCode(err) != "credential_unavailable" {
		t.Fatalf("missing resolver = %v", err)
	}
	s.SetGitCredentialResolver(sandboxtest.FixtureRepositoryCredential)
	for _, tc := range []struct {
		in   projectapi.Input
		code apperr.Code
	}{
		{projectapi.Input{CredentialID: "gone"}, "credential_missing"},
		{projectapi.Input{CredentialID: "gl"}, "credential_host_mismatch"},
		{projectapi.Input{CommitName: "Ada <ada@example.com>"}, "commit_name_invalid"},
		{projectapi.Input{CommitName: "Ada\nLovelace"}, "commit_name_invalid"},
		{projectapi.Input{CommitName: strings.Repeat("a", 121)}, "commit_name_invalid"},
		{projectapi.Input{CommitEmail: "not-an-email"}, "commit_email_invalid"},
		{projectapi.Input{CommitEmail: "a b@example.com"}, "commit_email_invalid"},
	} {
		in := base
		in.CredentialID, in.CommitName, in.CommitEmail = tc.in.CredentialID, tc.in.CommitName, tc.in.CommitEmail
		if _, err := s.Create(in, ""); projectErrCode(err) != tc.code {
			t.Fatalf("%+v: err = %v, want %s", tc.in, err, tc.code)
		}
	}
	in := base
	in.CredentialID, in.CommitName, in.CommitEmail = " gh ", " Ada Lovelace ", " ada@example.com "
	p, err := s.Create(in, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.CredentialID != "gh" || p.CommitName != "Ada Lovelace" || p.CommitEmail != "ada@example.com" {
		t.Fatalf("project = %+v", p)
	}
	in.RepoURL = "git@github.com:team/web.git"
	if _, err := s.Update(p.ID, in); projectErrCode(err) != "credential_protocol_mismatch" {
		t.Fatalf("token kept on an SSH address: %v", err)
	}
	in.CredentialID = ""
	if updated, err := s.Update(p.ID, in); err != nil || updated.CredentialID != "" {
		t.Fatalf("clearing the credential = %+v, %v", updated, err)
	}
}

func TestProjectDeleteUnbindsWorkflows(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	projectRemoval := lifecycle.NewProjectRemoval(db, project.NewRowDeletion(db), workflow.NewProjectDefaultsCleaner(db))
	projects := project.New(db, nil, projectRemoval)
	workflows := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	web, err := projects.Create(projectapi.Input{Name: "web", RepoURL: "https://github.com/team/web.git"}, "")
	if err != nil {
		t.Fatal(err)
	}
	api, err := projects.Create(projectapi.Input{Name: "api", RepoURL: "https://github.com/team/api.git"}, "")
	if err != nil {
		t.Fatal(err)
	}
	wf := workflowtest.Definition{ID: "wf-repos", Name: "repos", Graph: models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{ID: "e", Source: "in", Target: "out"}},
	}, Defaults: &models.WorkflowDefaults{Repos: []models.RepoChoice{{ProjectID: web.ID, Branch: "main"}, {ProjectID: api.ID}}}}
	if err := workflows.Save((*workflowapi.Definition)(&wf)); err != nil {
		t.Fatal(err)
	}
	if err := projects.Delete(web.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := workflows.Get(wf.ID)
	if got.Defaults == nil || len(got.Defaults.Repos) != 1 || got.Defaults.Repos[0].ProjectID != api.ID {
		t.Fatalf("defaults after delete = %+v", got.Defaults)
	}
	if _, err := projects.Get(web.ID); projectErrCode(err) != "project_not_found" {
		t.Fatalf("project not deleted: %v", err)
	}
}

func TestWorkflowSaveValidatesBoundRepos(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	projects := project.New(db, nil, nil)
	workflows := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	web, err := projects.Create(projectapi.Input{Name: "web", RepoURL: "https://github.com/team/web.git"}, "")
	if err != nil {
		t.Fatal(err)
	}
	graph := models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{ID: "e", Source: "in", Target: "out"}},
	}
	wf := workflowtest.Definition{ID: "wf-bind", Name: "bind", Graph: graph, Defaults: &models.WorkflowDefaults{Repos: []models.RepoChoice{
		{ProjectID: " " + web.ID + " ", Branch: " dev "}, {ProjectID: web.ID}, {ProjectID: " "},
	}}}
	if err := workflows.Save((*workflowapi.Definition)(&wf)); err != nil {
		t.Fatal(err)
	}
	got, _ := workflows.Get(wf.ID)
	if len(got.Defaults.Repos) != 1 || got.Defaults.Repos[0] != (models.RepoChoice{ProjectID: web.ID, Branch: "dev"}) {
		t.Fatalf("repos = %+v", got.Defaults.Repos)
	}
	for code, bad := range map[apperr.Code]models.RepoChoice{apperr.WorkflowRepoNotFound: {ProjectID: "missing"}, apperr.BranchInvalidRepo: {ProjectID: web.ID, Branch: "a b"}} {
		next := got
		next.Defaults = &models.WorkflowDefaults{Repos: []models.RepoChoice{bad}}
		if err := workflows.Save(&next); projectErrCode(err) != code {
			t.Fatalf("%+v: err = %v", bad, err)
		}
	}
	if _, err := projects.Snapshot([]models.RepoChoice{{ProjectID: "missing"}}); err == nil {
		t.Fatal("snapshot of a missing repository succeeded")
	} else if se := (*apperr.Error)(nil); errors.As(err, &se) && se.Status != http.StatusNotFound {
		t.Fatalf("snapshot error = %v", err)
	}
}
