package credential_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
)

func TestCodexRefreshTargetsSelectedCredentialAndCannotReviveIt(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	svc := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	login := `{"auth_mode":"chatgpt","tokens":{"access_token":"original","refresh_token":"refresh"}}`
	refreshed := `{"auth_mode":"chatgpt","tokens":{"access_token":"refreshed","refresh_token":"refresh"}}`
	first, err := svc.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "First", Value: login})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Second", Value: login})
	if err != nil {
		t.Fatal(err)
	}
	if err = saveCodexLoginForTest(svc, second.ID, refreshed); err != nil {
		t.Fatal(err)
	}
	_, got, ok := svc.ResolveSelectedValue(first.ID)
	if !ok || got != login {
		t.Fatal("refresh overwrote another credential")
	}
	_, got, ok = svc.ResolveSelectedValue(second.ID)
	if !ok || got != refreshed {
		t.Fatal("refresh did not update selected credential")
	}
	if err = svc.Revoke(second.ID); err != nil {
		t.Fatal(err)
	}
	if err = saveCodexLoginForTest(svc, second.ID, login); err == nil {
		t.Fatal("revoked credential revived")
	}
	if err = svc.Clear(first.ID); err != nil {
		t.Fatal(err)
	}
	if err = saveCodexLoginForTest(svc, first.ID, refreshed); err == nil {
		t.Fatal("cleared credential revived")
	}
}

func saveCodexLoginForTest(svc *credential.Service, id, content string) error {
	prev, err := svc.ReadCodexLogin(id)
	if err != nil {
		return err
	}
	_, err = svc.SaveCodexLogin(prev, content)
	return err
}
