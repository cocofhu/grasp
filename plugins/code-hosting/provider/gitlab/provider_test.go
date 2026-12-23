package gitlab

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
)

func TestGitLabProviderContract(t *testing.T) {
	codehostingtest.RunContractTests(t, New)
}

func TestGitLabRepositoryIdentity(t *testing.T) {
	p := New()
	ctx := context.Background()
	origin, err := p.CredentialOrigin("")
	if err != nil || origin != "https://gitlab.com" {
		t.Fatalf("GitLab origin = %q, %v", origin, err)
	}
	row, err := p.MatchRepository(ctx, api.RepositoryCredential{Origin: origin, Scope: origin, Login: "other"})
	if err != nil || row.Kind != api.CredentialGitLabHTTPS || row.Login != "" {
		t.Fatal("GitLab credential changed its catalog kind or account label")
	}
}
