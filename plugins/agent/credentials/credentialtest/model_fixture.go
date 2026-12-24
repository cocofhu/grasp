package credentialtest

import (
	"testing"

	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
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
