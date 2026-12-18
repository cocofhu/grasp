package project_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"

	"github.com/cocofhu/grasp/internal/apperr"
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
