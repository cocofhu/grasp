package services

import (
	"testing"

	"github.com/cocofhu/grasp/internal/modelconfig"
)

func TestCodexRefreshTargetsSelectedCredentialAndCannotReviveIt(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	svc := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	login := `{"auth_mode":"chatgpt","tokens":{"access_token":"original","refresh_token":"refresh"}}`
	refreshed := `{"auth_mode":"chatgpt","tokens":{"access_token":"refreshed","refresh_token":"refresh"}}`
	first, err := svc.Create(CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "First", Value: login})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "Second", Value: login})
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

func saveCodexLoginForTest(svc *CredentialService, id, content string) error {
	prev, err := svc.ReadCodexLogin(id)
	if err != nil {
		return err
	}
	_, err = svc.SaveCodexLogin(prev, content)
	return err
}
