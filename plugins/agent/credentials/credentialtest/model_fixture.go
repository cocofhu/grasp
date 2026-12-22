package credentialtest

import (
	"testing"

	"github.com/cocofhu/grasp/internal/envauth"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
)

type modelKeyCreator interface {
	Create(credentialapi.CredentialInput) (credentialapi.CredentialView, error)
}

// CreateModelKey saves a synthetic DeepSeek credential for model routing tests.
func CreateModelKey(t *testing.T, s modelKeyCreator, name string) credentialapi.CredentialView {
	t.Helper()
	credential, err := s.Create(credentialapi.CredentialInput{Purpose: envauth.CredentialPurposeModelAPI, Issuer: "deepseek", Name: name, Value: "private-model-key"})
	if err != nil {
		t.Fatal(err)
	}
	return credential
}
