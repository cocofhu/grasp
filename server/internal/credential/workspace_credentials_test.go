package credential_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/lifecycle/lifecycletest"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestWorkspaceCredentialsCRUDAndResolution(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Credential workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	created, err := s.Create(credentialapi.CredentialInput{Purpose: "mcp", Type: "mcp", Name: "MCP", EnvKey: "MCP_TOKEN", Value: "secret-value"})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Configured || created.Masked == "secret-value" || created.Masked == "" {
		t.Fatalf("unsafe view: %+v", created)
	}
	var raw credentialtest.Record
	if err := db.First(&raw, "id = ?", created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if raw.ValueEnc == "secret-value" || raw.ValueEnc == "" {
		t.Fatalf("plaintext/empty ciphertext: %q", raw.ValueEnc)
	}
	rows, err := s.List()
	if err != nil || len(rows) != 1 {
		t.Fatalf("list: n=%d err=%v", len(rows), err)
	}
	ref := "credential:" + created.ID
	resolved := s.ResolveReferences()
	if resolved[ref] != "secret-value" {
		t.Fatalf("resolved=%v", resolved)
	}
	updated, err := s.Update(created.ID, credentialapi.CredentialInput{Value: "rotated"})
	if err != nil || !updated.Configured {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if s.ResolveReferences()[ref] != "rotated" {
		t.Fatal("rotation not resolved")
	}
	if err := s.Clear(created.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ResolveReferences()[ref]; ok {
		t.Fatal("cleared credential still resolved")
	}
	if _, err := s.Update(created.ID, credentialapi.CredentialInput{Value: "again"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(created.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ResolveReferences()[ref]; ok {
		t.Fatal("revoked credential still resolved")
	}
}

func TestWorkspaceCredentialEmptyStoreDoesNotCreateSlots(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Empty slots", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	if rows, err := s.List(); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("list: n=%d err=%v", len(rows), err)
	}
	logged := captureLog(t)

	if refs := s.ResolveReferences(); len(refs) != 0 {
		t.Fatalf("empty slots resolved: %v", refs)
	}
	if out := logged(); strings.Contains(out, "undecryptable") {
		t.Fatalf("empty slots logged as undecryptable:\n%s", out)
	}
}

func TestWorkspaceCredentialRejectsReservedAndInvalidKeys(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Reserved keys", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	for _, in := range []credentialapi.CredentialInput{
		{Purpose: "custom", Type: "custom", Name: "artifact", EnvKey: "GRASP_ARTIFACT_TOKEN", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "artifact-url", EnvKey: "GRASP_ARTIFACT_URL", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "root", EnvKey: "CONFIG_ROOT", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "bad", EnvKey: "vars.repo_url", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "bad-chars", EnvKey: "A-B", Value: "v"},
	} {
		if _, err := s.Create(in); !errors.Is(err, credentialapi.ErrCredentialEnvKey) {
			t.Fatalf("%s: want credentialapi.ErrCredentialEnvKey, got %v", in.Name, err)
		}
	}
	for _, typ := range []string{"workflow"} {
		if _, err := s.Create(credentialapi.CredentialInput{Purpose: models.CredentialPurpose(typ), Type: models.CredentialType(typ), Name: typ, EnvKey: "X", Value: "v"}); !errors.Is(err, credentialapi.ErrCredentialPurpose) {
			t.Fatalf("%s: adapter type must not be creatable, got %v", typ, err)
		}
	}
	created, err := s.Create(credentialapi.CredentialInput{Purpose: "custom", Type: "custom", Name: "ok", EnvKey: "MY_TOKEN", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(created.ID, credentialapi.CredentialInput{EnvKey: "GRASP_ARTIFACT_TOKEN"}); !errors.Is(err, credentialapi.ErrCredentialEnvKey) {
		t.Fatalf("update to reserved key: got %v", err)
	}
}

func TestWorkspaceCredentialEnvKeysIgnoreEmptySlots(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Empty slots", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	if _, err := s.List(); err != nil {
		t.Fatal(err)
	}
	if keys := s.CredentialEnvKeys(); len(keys) != 0 {
		t.Fatalf("empty default slots must not block Run env: %v", keys)
	}
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "GitHub", EnvKey: "GITHUB_TOKEN", Value: "ghp"}); err != nil {
		t.Fatal(err)
	}
	if keys := s.CredentialEnvKeys(); len(keys) != 0 {
		t.Fatalf("Git key became a global environment binding: %v", keys)
	}
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "mcp", Type: "mcp", Name: "MCP", EnvKey: "MCP_TOKEN", Value: "service-token"}); err != nil {
		t.Fatal(err)
	}
	keys := s.CredentialEnvKeys()
	if _, ok := keys["MCP_TOKEN"]; !ok || len(keys) != 1 {
		t.Fatalf("generic credential should be protected: %v", keys)
	}

}

func TestCodexLoginFileCredentialMaskRejectAndSave(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Codex login", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	login := `{"auth_mode":"chatgpt","tokens":{"access_token":"at","refresh_token":"rt"}}`
	slot, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "codex", Name: "Codex personal", Value: login})
	if err != nil {
		t.Fatal(err)
	}
	saved := slot
	rawView, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawView), "access_token") || strings.Contains(string(rawView), login) || saved.Masked != "••••••••" {
		t.Fatalf("view leaked login file: %s", rawView)
	}
	if _, got, ok := s.ResolveSelectedValue(slot.ID); !ok || got != login {
		t.Fatal("resolve lost the login file")
	}
	var before credentialtest.Record
	if err := db.First(&before, "id = ?", slot.ID).Error; err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"sk-live", `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-live"}`, "  \n"} {
		if _, err := s.Update(slot.ID, credentialapi.CredentialInput{Value: bad}); !errors.Is(err, runtime.ErrCodexLoginFileAPIKey) && !errors.Is(err, runtime.ErrCodexLoginFileEmpty) {
			t.Fatalf("reject %q: %v", bad, err)
		}
	}
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "extra", Value: "sk-live"}); !errors.Is(err, runtime.ErrCodexLoginFileAPIKey) {
		t.Fatalf("create api key: %v", err)
	}
	var afterReject credentialtest.Record
	if err := db.First(&afterReject, "id = ?", slot.ID).Error; err != nil {
		t.Fatal(err)
	}
	if afterReject.ValueEnc != before.ValueEnc || !afterReject.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("rejected paste overwrote the login file")
	}
	stored, err := s.ReadCodexLogin(slot.ID)
	if err != nil || stored.Body != login {
		t.Fatalf("load login: %v", err)
	}
	refreshed := `{"auth_mode":"chatgpt","tokens":{"access_token":"new","refresh_token":"rt2"}}`
	rev, err := s.SaveCodexLogin(stored, refreshed)
	if err != nil || rev != stored.Revision+1 {
		t.Fatalf("save renewed login: rev=%d err=%v", rev, err)
	}
	later := `{"auth_mode":"chatgpt","tokens":{"access_token":"later","refresh_token":"rt3"}}`
	if _, err := s.SaveCodexLogin(stored, later); !errors.Is(err, credentialapi.ErrCodexLoginConflict) {
		t.Fatalf("stale save must lose to the stored login: %v", err)
	}
	if _, got, ok := s.ResolveSelectedValue(slot.ID); !ok || got != refreshed {
		t.Fatalf("stored login=%q", got)
	}
	listed, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	blob, _ := json.Marshal(listed)
	if strings.Contains(string(blob), "later") || strings.Contains(string(blob), "refresh_token") {
		t.Fatalf("list leaked login file: %s", blob)
	}
}

func TestCredentialAliasIsUniqueWithinKind(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "Alias workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Cursor", Value: "first-key"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Type: "ai", Provider: "cursor", Name: "cursor", EnvKey: envauth.EnvCursorAPIKey, Value: "dup"})
	var taken *credentialapi.CredentialAliasTakenError
	if !errors.As(err, &taken) || taken.Alias != "Cursor" {
		t.Fatalf("duplicate alias: %v", err)
	}
	work, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Type: "ai", Provider: "cursor", Name: "工作号", EnvKey: envauth.EnvCursorAPIKey, Value: "work-key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "工作号", EnvKey: envauth.EnvGitHubToken, Value: "gh"}); err != nil {
		t.Fatalf("same alias on another kind: %v", err)
	}
	key, value, ok := s.ResolveSelectedValue(work.ID)
	if !ok || key != envauth.EnvCursorAPIKey || value != "work-key" {
		t.Fatalf("selected=%s %s %v", key, value, ok)
	}

	if err := s.Clear(work.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceCredentialRequiresMasterKey(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	_, err := createWorkspaceFixture(db, "No key", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, "")
	if _, err := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential).Create(credentialapi.CredentialInput{Purpose: "custom", Type: "custom", Name: "x", EnvKey: "X", Value: "v"}); !errors.Is(err, crypto.ErrNoSecretsKey) {
		t.Fatalf("expected missing key, got %v", err)
	}
}

func TestModelAPIKeyProviderAndMasking(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	created, err := s.Create(credentialapi.CredentialInput{Purpose: "model_api", Issuer: "deepseek", Provider: "deepseek", Name: "DeepSeek model key", Value: "synthetic-dsh-key"})
	if err != nil {
		t.Fatal(err)
	}
	if created.EnvKey != "" || !created.Configured || created.Masked != "••••••••" {
		t.Fatalf("incorrect DeepSeek credential metadata: %+v", created)
	}
	encoded, err := json.Marshal(created)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "synthetic-dsh-key") {
		t.Fatal("credential response leaked the key")
	}
	key, value, ok := s.ResolveSelectedValue(created.ID)
	if !ok || key != "" || value != "synthetic-dsh-key" {
		t.Fatal("DeepSeek credential selection did not resolve")
	}
}
