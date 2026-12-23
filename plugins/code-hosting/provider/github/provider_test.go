package github

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
)

func TestGitHubProviderContract(t *testing.T) {
	codehostingtest.RunContractTests(t, New)
}

func TestGitHubRepositoryIdentity(t *testing.T) {
	p := New()
	ctx := context.Background()
	origin, err := p.CredentialOrigin("")
	if err != nil || origin != "https://github.com" {
		t.Fatalf("GitHub origin = %q, %v", origin, err)
	}
	row, err := p.MatchRepository(ctx, api.RepositoryCredential{Origin: origin, Scope: origin, Login: "octocat"})
	if err != nil || row.Kind != api.CredentialGitHubHTTPS || row.Login != "octocat" {
		t.Fatal("GitHub credential lost its catalog kind or account label")
	}
}
