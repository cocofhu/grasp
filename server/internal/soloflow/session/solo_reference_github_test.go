package session

import (
	"testing"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestPickGitHubToken(t *testing.T) {
	creds := []sandbox.GitCredential{
		{Kind: "ssh", Scope: "github.com", Secret: "ssh"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "https://gitlab.com", Secret: "gitlab"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "", Secret: "host"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "github.com", Secret: "host2"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "https://github.com/acme/web.git", Secret: "repo"},
		{Kind: sandbox.RepoCredentialGitHubHTTPS, Scope: "://bad", Secret: "bad"},
	}
	if got := hostingapi.PickGitHubToken(creds, "ACME", "Web"); got != "repo" {
		t.Fatalf("repo scope: %q", got)
	}
	if got := hostingapi.PickGitHubToken(creds, "acme", "api"); got != "host" {
		t.Fatalf("host scope: %q", got)
	}
	if got := hostingapi.PickGitHubToken(nil, "a", "b"); got != "" {
		t.Fatalf("anonymous: %q", got)
	}
}
