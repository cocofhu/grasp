package codehostingtest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func RunContractTests(t *testing.T, newProvider func() api.Provider) {
	t.Helper()
	p := newProvider()
	ctx := context.Background()

	t.Run("credential authority", func(t *testing.T) {
		origin, err := p.CredentialOrigin(ctx, "")
		if err != nil || !strings.HasPrefix(origin, "https://") {
			t.Fatalf("default origin = %q, %v", origin, err)
		}
		origin, err = p.CredentialOrigin(ctx, " Code.Example:8443/ ")
		if err != nil || origin != "https://code.example:8443" {
			t.Fatalf("configured origin = %q, %v", origin, err)
		}
		for _, raw := range []string{"https://code.example/repo", "https://user@code.example", "https://code.example/?token=sample"} {
			if _, err := p.CredentialOrigin(ctx, raw); !errors.Is(err, models.ErrGitCredentialHost) {
				t.Errorf("origin %q: %v", raw, err)
			}
		}
	})

	t.Run("repository credential", func(t *testing.T) {
		input := api.RepositoryCredential{
			Repository: "checkout", Origin: "https://code.example:8443", Scope: "https://code.example:8443/Team/Repo.git", Secret: "synthetic-token",
		}
		row, err := p.MatchRepository(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		if row.ID != "repo:checkout" || row.Scope != "https://code.example:8443/Team/Repo" || row.Secret != input.Secret {
			t.Fatal("credential did not keep its repository scope and selected value")
		}
		for _, scope := range []string{"http://code.example:8443/Team/Repo", "https://code.example:8444/Team/Repo", "https://other.example/Team/Repo"} {
			input.Scope = scope
			if _, err := p.MatchRepository(ctx, input); !errors.Is(err, models.ErrGitCredentialHost) {
				t.Errorf("repository %q: %v", scope, err)
			}
		}
		input.Origin, input.Scope = "", "https://code.example:8443/Team/Repo"
		if _, err := p.MatchRepository(ctx, input); !errors.Is(err, models.ErrGitCredentialHost) {
			t.Errorf("repository without a credential origin: %v", err)
		}
	})

	t.Run("shipped delivery instructions", func(t *testing.T) {
		zh := p.DeliveryInstructions(ctx, lang.ZH)
		en := p.DeliveryInstructions(ctx, lang.EN)
		if zh == "" || en == "" || zh == en || p.DeliveryInstructions(ctx, "") != zh {
			t.Fatal("delivery role lost its localized provider instructions or default")
		}
	})
}
