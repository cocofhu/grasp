package gitlab

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/codehostingtest"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestGitLabProviderContract(t *testing.T) {
	codehostingtest.RunContractTests(t, New)
}

func TestGitLabRepositoryIdentityAndDelivery(t *testing.T) {
	p := New()
	ctx := context.Background()
	origin, err := p.CredentialOrigin(ctx, "")
	if err != nil || origin != "https://gitlab.com" {
		t.Fatalf("GitLab origin = %q, %v", origin, err)
	}
	row, err := p.MatchRepository(ctx, api.RepositoryCredential{Origin: origin, Scope: origin, Login: "other"})
	if err != nil || row.Kind != api.CredentialGitLabHTTPS || row.Login != "" {
		t.Fatal("GitLab credential changed its catalog kind or account label")
	}
	for _, l := range lang.Supported {
		instructions := p.DeliveryInstructions(ctx, l)
		if !strings.Contains(instructions, "glab mr list") || !strings.Contains(instructions, "glab mr create") {
			t.Errorf("GitLab delivery in %s lost its list/create commands", l)
		}
	}
}
