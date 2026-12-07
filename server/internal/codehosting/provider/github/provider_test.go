package github

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/codehostingtest"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestGitHubProviderContract(t *testing.T) {
	codehostingtest.RunContractTests(t, New)
}

func TestGitHubRepositoryIdentityAndDelivery(t *testing.T) {
	p := New()
	ctx := context.Background()
	origin, err := p.CredentialOrigin(ctx, "")
	if err != nil || origin != "https://github.com" {
		t.Fatalf("GitHub origin = %q, %v", origin, err)
	}
	row, err := p.MatchRepository(ctx, api.RepositoryCredential{Origin: origin, Scope: origin, Login: "octocat"})
	if err != nil || row.Kind != api.CredentialGitHubHTTPS || row.Login != "octocat" {
		t.Fatal("GitHub credential lost its catalog kind or account label")
	}
	for _, l := range lang.Supported {
		instructions := p.DeliveryInstructions(ctx, l)
		if !strings.Contains(instructions, "gh pr list") || !strings.Contains(instructions, "gh pr create") {
			t.Errorf("GitHub delivery in %s lost its list/create commands", l)
		}
	}
}
