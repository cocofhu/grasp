package codehosting

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitcredential"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
)

func TestRegisteredProvidersRunContract(t *testing.T) {
	providers := Builtins()
	names := providers.Names()
	if !slices.Equal(names, []api.Name{api.GitHub, api.GitLab}) {
		t.Fatalf("registered code hosts = %v", names)
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			provider, ok := providers.Lookup(name)
			if !ok {
				t.Fatal("code host was listed without its provider")
			}
			codehostingtest.RunContractTests(t, func() api.Provider { return provider })
		})
	}
}

func TestCredentialProviderSelection(t *testing.T) {
	for _, tc := range []struct {
		alias  string
		env    string
		origin string
	}{
		{" Gh ", gitcredential.EnvGitHubToken, "https://github.com"},
		{" GITLAB ", gitcredential.EnvGitLabToken, "https://gitlab.com"},
		{"glab", gitcredential.EnvGitLabToken, "https://gitlab.com"},
		{"github", gitcredential.EnvGitHubToken, "https://github.com"},
	} {
		origin, err := CredentialOrigin(tc.alias, "")
		if err != nil || origin != tc.origin || Builtins().CredentialEnv(tc.alias) != tc.env {
			t.Fatalf("provider %q: origin %q, %v", tc.alias, origin, err)
		}
		if _, ok := Builtins().ForCredentialEnv(tc.env); !ok {
			t.Errorf("provider %q is unavailable for its token key", tc.alias)
		}
	}
	if Builtins().CredentialEnv("other") != "" {
		t.Fatal("unknown credential provider acquired a built-in token key")
	}
	origin, err := CredentialOrigin("other", "HTTP.example")
	if err != nil || origin != "https://http.example" {
		t.Fatalf("explicit origin with an unknown provider: %q, %v", origin, err)
	}
}
