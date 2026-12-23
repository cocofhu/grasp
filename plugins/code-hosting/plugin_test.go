package codehosting

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
)

func TestRegisterOwnsReferenceClient(t *testing.T) {
	first, err := Register(registry.Env{}, Inputs{})
	if err != nil || first.GitHubClient == nil {
		t.Fatalf("first registration: %v, %v", first, err)
	}
	second, err := Register(registry.Env{}, Inputs{})
	if err != nil || second.GitHubClient == nil || second.GitHubClient == first.GitHubClient {
		t.Fatalf("expected an independent client: %v, %v", second, err)
	}
}
