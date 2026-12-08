package services

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"gorm.io/gorm"
)

func setCredentialKey(t *testing.T) {
	t.Helper()
	credentialtest.SetKey(t)
}

func TestWorkspaceCredentialsCRUDAndResolution(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Credential workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	created, err := s.Create(CredentialInput{Purpose: "mcp", Type: "mcp", Name: "MCP", EnvKey: "MCP_TOKEN", Value: "secret-value"})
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
	updated, err := s.Update(created.ID, CredentialInput{Value: "rotated"})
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
	if _, err := s.Update(created.ID, CredentialInput{Value: "again"}); err != nil {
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
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Empty slots", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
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
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Reserved keys", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	for _, in := range []CredentialInput{
		{Purpose: "custom", Type: "custom", Name: "artifact", EnvKey: "GRASP_ARTIFACT_TOKEN", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "artifact-url", EnvKey: "GRASP_ARTIFACT_URL", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "root", EnvKey: "CONFIG_ROOT", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "bad", EnvKey: "vars.repo_url", Value: "v"},
		{Purpose: "custom", Type: "custom", Name: "bad-chars", EnvKey: "A-B", Value: "v"},
	} {
		if _, err := s.Create(in); !errors.Is(err, ErrCredentialEnvKey) {
			t.Fatalf("%s: want ErrCredentialEnvKey, got %v", in.Name, err)
		}
	}
	for _, typ := range []string{"workflow"} {
		if _, err := s.Create(CredentialInput{Purpose: models.CredentialPurpose(typ), Type: models.CredentialType(typ), Name: typ, EnvKey: "X", Value: "v"}); !errors.Is(err, ErrCredentialPurpose) {
			t.Fatalf("%s: adapter type must not be creatable, got %v", typ, err)
		}
	}
	created, err := s.Create(CredentialInput{Purpose: "custom", Type: "custom", Name: "ok", EnvKey: "MY_TOKEN", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(created.ID, CredentialInput{EnvKey: "GRASP_ARTIFACT_TOKEN"}); !errors.Is(err, ErrCredentialEnvKey) {
		t.Fatalf("update to reserved key: got %v", err)
	}
}

func TestWorkspaceCredentialEnvKeysIgnoreEmptySlots(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Empty slots", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	if _, err := s.List(); err != nil {
		t.Fatal(err)
	}
	if keys := s.CredentialEnvKeys(); len(keys) != 0 {
		t.Fatalf("empty default slots must not block Run env: %v", keys)
	}
	if _, err := s.Create(CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "GitHub", EnvKey: "GITHUB_TOKEN", Value: "ghp"}); err != nil {
		t.Fatal(err)
	}
	if keys := s.CredentialEnvKeys(); len(keys) != 0 {
		t.Fatalf("Git key became a global environment binding: %v", keys)
	}
	if _, err := s.Create(CredentialInput{Purpose: "mcp", Type: "mcp", Name: "MCP", EnvKey: "MCP_TOKEN", Value: "service-token"}); err != nil {
		t.Fatal(err)
	}
	keys := s.CredentialEnvKeys()
	if _, ok := keys["MCP_TOKEN"]; !ok || len(keys) != 1 {
		t.Fatalf("generic credential should be protected: %v", keys)
	}

}

func TestCodexLoginFileCredentialMaskRejectAndSave(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Codex login", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	login := `{"auth_mode":"chatgpt","tokens":{"access_token":"at","refresh_token":"rt"}}`
	slot, err := s.Create(CredentialInput{Purpose: "tool_auth", ToolID: "codex", Name: "Codex personal", Value: login})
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
		if _, err := s.Update(slot.ID, CredentialInput{Value: bad}); !errors.Is(err, runtime.ErrCodexLoginFileAPIKey) && !errors.Is(err, runtime.ErrCodexLoginFileEmpty) {
			t.Fatalf("reject %q: %v", bad, err)
		}
	}
	if _, err := s.Create(CredentialInput{Purpose: "tool_auth", ToolID: "codex", Type: "ai", Provider: "codex", Name: "extra", Value: "sk-live"}); !errors.Is(err, runtime.ErrCodexLoginFileAPIKey) {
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
	setCredentialKey(t)
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "Alias workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	if _, err := s.Create(CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Cursor", Value: "first-key"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Type: "ai", Provider: "cursor", Name: "cursor", EnvKey: envauth.EnvCursorAPIKey, Value: "dup"})
	var taken *CredentialAliasTakenError
	if !errors.As(err, &taken) || taken.Alias != "Cursor" {
		t.Fatalf("duplicate alias: %v", err)
	}
	work, err := s.Create(CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Type: "ai", Provider: "cursor", Name: "工作号", EnvKey: envauth.EnvCursorAPIKey, Value: "work-key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(CredentialInput{Purpose: "git", Type: "git", Provider: "github", Name: "工作号", EnvKey: envauth.EnvGitHubToken, Value: "gh"}); err != nil {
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
	db := newTestDB(t)
	_, err := createWorkspaceFixture(db, "No key", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.SecretsKeyEnv, "")
	if _, err := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential).Create(CredentialInput{Purpose: "custom", Type: "custom", Name: "x", EnvKey: "X", Value: "v"}); !errors.Is(err, crypto.ErrNoSecretsKey) {
		t.Fatalf("expected missing key, got %v", err)
	}
}

func TestModelAPIKeyProviderAndMasking(t *testing.T) {
	setCredentialKey(t)
	db := newTestDB(t)
	s := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	created, err := s.Create(CredentialInput{Purpose: "model_api", Issuer: "deepseek", Provider: "deepseek", Name: "DeepSeek model key", Value: "synthetic-dsh-key"})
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

func TestRemoveDropsBoundConnectionsAndKeepsConfigurationsUnavailable(t *testing.T) {
	db, connections, configurations, key, connection, configuration := newModelConfigurationFixture(t)
	credentials := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	other := newModelKey(t, credentials, "Other account")
	otherConnection, err := connections.Create(connectionInput(other.ID))
	if err != nil {
		t.Fatal(err)
	}
	git, err := credentials.Create(CredentialInput{Purpose: "git", Provider: "github", Name: "GitHub", Value: "ghp-synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if err := credentials.Remove(git.ID); err != nil {
		t.Fatalf("git credential not removed: %v", err)
	}
	if _, err := credentials.Get(git.ID); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("removed git credential still readable: %v", err)
	}
	if got, err := connections.Get(connection.ID); err != nil || got.CredentialID != key.ID {
		t.Fatalf("removing a git credential changed a model connection: %+v %v", got, err)
	}
	if err := credentials.Remove(git.ID); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	if err := credentials.Remove("missing-account"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("missing account: %v", err)
	}
	if err := credentials.Clear(key.ID); err != nil {
		t.Fatal(err)
	}
	cleared, err := credentials.Get(key.ID)
	if err != nil || cleared.Configured || cleared.Name != key.Name {
		t.Fatalf("clear removed the account row: %+v %v", cleared, err)
	}
	if _, _, ok := credentials.ResolveSelectedValue(key.ID); ok {
		t.Fatal("cleared secret is still readable")
	}
	if _, err := connections.Get(connection.ID); err != nil {
		t.Fatal("clear removed a model connection", err)
	}
	if err := credentials.Remove(key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.Get(key.ID); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("removed account still readable: %v", err)
	}
	rows, err := credentials.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == key.ID {
			t.Fatal("list still returns the removed account")
		}
	}
	if _, _, ok := credentials.ResolveSelectedValue(key.ID); ok {
		t.Fatal("removed secret is still readable")
	}
	var stored credentialtest.Record
	if err := db.First(&stored, "id = ?", key.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("credential row remained: %+v %v", stored, err)
	}
	if _, err := connections.Get(connection.ID); !errors.Is(err, modelconfigapi.ErrModelConnectionNotFound) {
		t.Fatalf("bound connection remained: %v", err)
	}
	if got, err := connections.Get(otherConnection.ID); err != nil || got.CredentialID != other.ID {
		t.Fatalf("unrelated connection changed: %+v %v", got, err)
	}
	kept, err := configurations.Get(configuration.ID)
	if err != nil || kept.Name == "" {
		t.Fatal("model configuration was deleted", err)
	}
	resolved, err := connections.Resolve("opencode", modelrouting.Binding{Kind: "configuration", ConfigurationID: configuration.ID})
	if err == nil || resolved.Secret != "" {
		t.Fatalf("configuration did not fail closed: %+v %v", resolved, err)
	}
	if err := credentials.Remove(other.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := credentials.ResolveSelectedValue(other.ID); ok {
		t.Fatal("configured account secret remained readable")
	}
	if _, err := connections.Get(otherConnection.ID); !errors.Is(err, modelconfigapi.ErrModelConnectionNotFound) {
		t.Fatal("configured account connection remained", err)
	}
}

func TestRemoveRollsBackWhenAccountDeleteFails(t *testing.T) {
	db, connections, _, key, connection, _ := newModelConfigurationFixture(t)
	credentials := NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	const hook = "fail-model-api-account-delete"
	if err := db.Callback().Delete().Before("gorm:delete").Register(hook, func(tx *gorm.DB) {
		if tx.Statement != nil && (tx.Statement.Table == "credentials" || (tx.Statement.Schema != nil && tx.Statement.Schema.Table == "credentials")) {
			_ = tx.AddError(errors.New("forced account delete failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Delete().Remove(hook) })
	if err := credentials.Remove(key.ID); err == nil {
		t.Fatal("expected account deletion to fail")
	}
	if _, err := credentials.Get(key.ID); err != nil {
		t.Fatal("account was removed despite the failure", err)
	}
	if _, value, ok := credentials.ResolveSelectedValue(key.ID); !ok || value != "private-model-key" {
		t.Fatalf("secret changed after rollback: ok=%v value=%q", ok, value)
	}
	if got, err := connections.Get(connection.ID); err != nil || got.CredentialID != key.ID {
		t.Fatalf("connection was removed despite the failure: %+v %v", got, err)
	}
}
