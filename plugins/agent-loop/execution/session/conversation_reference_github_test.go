package session

import (
	"testing"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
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
