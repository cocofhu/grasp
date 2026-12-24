package api_test

import (
	"testing"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

func TestPickGitHubToken(t *testing.T) {
	creds := []hostingapi.GitCredential{
		{Kind: "ssh", Scope: "github.com", Secret: "ssh"},
		{Kind: hostingapi.CredentialGitHubHTTPS, Scope: "https://gitlab.com", Secret: "gitlab"},
		{Kind: hostingapi.CredentialGitHubHTTPS, Scope: "", Secret: "host"},
		{Kind: hostingapi.CredentialGitHubHTTPS, Scope: "github.com", Secret: "host2"},
		{Kind: hostingapi.CredentialGitHubHTTPS, Scope: "https://github.com/acme/web.git", Secret: "repo"},
		{Kind: hostingapi.CredentialGitHubHTTPS, Scope: "://bad", Secret: "bad"},
	}
	calls := 0
	access := hostingapi.NewRepositoryAccess(func(repos []gitref.SessionRepo) []hostingapi.GitCredential {
		calls++
		if len(repos) != 1 || repos[0].RepositoryID != "web" {
			return nil
		}
		return creds
	})
	token := hostingapi.GitHubReferences(access)
	if token == nil || calls != 0 {
		t.Fatal("expected a lazy GitHub selector")
	}
	repos := []gitref.SessionRepo{{RepositoryID: "web"}}
	if got := token(repos, "ACME", "Web"); got != "repo" {
		t.Fatalf("repo scope: %q", got)
	}
	if got := token(repos, "acme", "api"); got != "host" {
		t.Fatalf("host scope: %q", got)
	}
	if got := token(nil, "a", "b"); got != "" {
		t.Fatalf("anonymous: %q", got)
	}
	if calls != 3 || hostingapi.GitHubReferences(hostingapi.RepositoryAccess{}) != nil {
		t.Fatal("the provider must resolve each request and reject an unbound catalog")
	}
}
