package session

import (
	"testing"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/gateway"
)

func TestPickGitHubToken(t *testing.T) {
	creds := []gateway.GitCredential{
		{Kind: "ssh", Scope: "github.com", Secret: "ssh"},
		{Kind: gateway.RepoCredentialGitHubHTTPS, Scope: "https://gitlab.com", Secret: "gitlab"},
		{Kind: gateway.RepoCredentialGitHubHTTPS, Scope: "", Secret: "host"},
		{Kind: gateway.RepoCredentialGitHubHTTPS, Scope: "github.com", Secret: "host2"},
		{Kind: gateway.RepoCredentialGitHubHTTPS, Scope: "https://github.com/acme/web.git", Secret: "repo"},
		{Kind: gateway.RepoCredentialGitHubHTTPS, Scope: "://bad", Secret: "bad"},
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
