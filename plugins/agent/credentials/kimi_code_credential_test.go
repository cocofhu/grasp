package credential_test

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
)

func TestKimiCodeRejectsOAuthLoginFile(t *testing.T) {
	credentialtest.SetKey(t)
	service := lifecycletest.NewCredentialService(databasetest.TemporarySQLite(t), modelconfig.DeleteConnectionsForCredential)
	plain, err := service.Create(credentialapi.CredentialInput{
		Purpose: "tool_auth", ToolID: "kimi_code", Name: "Platform", Value: "sk-kimi-plain-test",
	})
	if err != nil || plain.EnvKey != "GRASP_KIMI_CODE_API_KEY" || plain.SecretKind != "api_key" {
		t.Fatalf("plain key: %+v %v", plain, err)
	}
	login := `{"access_token":"tok","refresh_token":"ref"}`
	if _, err := service.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "kimi_code", Name: "Login", Value: login}); !errors.Is(err, credentialapi.ErrKimiCodeAPIKeyOnly) {
		t.Fatalf("login file accepted on create: %v", err)
	}
	nested := `{"credentials":[{"refresh_token":"ref"}]}`
	if _, err := service.Update(plain.ID, credentialapi.CredentialInput{Value: nested}); !errors.Is(err, credentialapi.ErrKimiCodeAPIKeyOnly) {
		t.Fatalf("nested login file accepted on update: %v", err)
	}
	if _, err := service.Update(plain.ID, credentialapi.CredentialInput{Value: "sk-rotated-kimi-test"}); err != nil {
		t.Fatal(err)
	}
}
