package repositories_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func repositoryErrCode(err error) apperr.Code {
	var se *apperr.Error
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

func TestRepositoryValidatesCredentialAndCommitAuthor(t *testing.T) {
	s := repositories.New(databasetest.TemporarySQLite(t), nil, nil)
	base := repositoryapi.Input{Name: "web", RepoURL: "https://github.com/team/web.git"}
	if _, err := s.Create(repositoryapi.Input{Name: "x", RepoURL: base.RepoURL, CredentialID: "gh"}, ""); repositoryErrCode(err) != "credential_unavailable" {
		t.Fatalf("missing resolver = %v", err)
	}
	s.SetGitCredentialResolver(sandboxtest.FixtureRepositoryCredential)
	for _, tc := range []struct {
		in   repositoryapi.Input
		code apperr.Code
	}{
		{repositoryapi.Input{CredentialID: "gone"}, "credential_missing"},
		{repositoryapi.Input{CredentialID: "gl"}, "credential_host_mismatch"},
		{repositoryapi.Input{CommitName: "Ada <ada@example.com>"}, "commit_name_invalid"},
		{repositoryapi.Input{CommitName: "Ada\nLovelace"}, "commit_name_invalid"},
		{repositoryapi.Input{CommitName: strings.Repeat("a", 121)}, "commit_name_invalid"},
		{repositoryapi.Input{CommitEmail: "not-an-email"}, "commit_email_invalid"},
		{repositoryapi.Input{CommitEmail: "a b@example.com"}, "commit_email_invalid"},
	} {
		in := base
		in.CredentialID, in.CommitName, in.CommitEmail = tc.in.CredentialID, tc.in.CommitName, tc.in.CommitEmail
		if _, err := s.Create(in, ""); repositoryErrCode(err) != tc.code {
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
		t.Fatalf("repository = %+v", p)
	}
	in.RepoURL = "git@github.com:team/web.git"
	if _, err := s.Update(p.ID, in); repositoryErrCode(err) != "credential_protocol_mismatch" {
		t.Fatalf("token kept on an SSH address: %v", err)
	}
	in.CredentialID = ""
	if updated, err := s.Update(p.ID, in); err != nil || updated.CredentialID != "" {
		t.Fatalf("clearing the credential = %+v, %v", updated, err)
	}
}
