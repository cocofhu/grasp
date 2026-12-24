package codehosting

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
)

func TestRegisterGitHubEndpoint(t *testing.T) {
	out, err := Register(registry.Env{}, Inputs{})
	if err != nil || out.GitHub.BaseURL != "https://api.github.com" || out.GitHub.Client != nil {
		t.Fatalf("unexpected endpoint: %+v %v", out, err)
	}
}
