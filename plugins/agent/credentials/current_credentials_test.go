package credential_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
)

func TestCredentialReadsNeverCreateDefaultSlots(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	for range 2 {
		rows, err := s.List()
		if err != nil || rows == nil || len(rows) != 0 {
			t.Fatal("empty credential store did not return an empty array")
		}
		s.ResolveReferences()
		s.CredentialEnvKeys()
		var count int64
		if err := db.Model(&credentialtest.Record{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("read materialized credential slots")
		}
	}
}

func TestOnlyExplicitCurrentCredentialsAreVisibleAndUsable(t *testing.T) {
	credentialtest.SetKey(t)
	db := databasetest.TemporarySQLite(t)
	s := lifecycletest.NewCredentialService(db, modelconfig.DeleteConnectionsForCredential)
	ciphertext, err := crypto.Encrypt("synthetic-old-secret")
	if err != nil {
		t.Fatal(err)
	}
	rows := []credentialtest.Record{
		{ID: "old-untyped", Type: "ai", Provider: "cursor", Name: "Cursor", EnvKey: envauth.EnvCursorAPIKey},
		{ID: "old-custom", Type: "custom", Name: "Old custom", EnvKey: "OLD_TOKEN"},
		{ID: "old-slot", Purpose: "tool_auth", ToolID: "cursor", Issuer: "cursor", Type: "ai", Provider: "cursor", SecretKind: "api_key", SecretRevision: 1, Name: "Cursor", EnvKey: envauth.EnvCursorAPIKey, BuiltinSlot: envauth.EnvCursorAPIKey},
		{ID: "old-model", Purpose: "model_api", Issuer: "deepseek", Type: "ai", Provider: "deepseek", SecretKind: "api_key", Name: "Missing revision"},
		{ID: "old-git", Purpose: "git", Issuer: "gitlab", Type: "git", Provider: "gitlab", SecretKind: "token", SecretRevision: 1, Name: "Missing host", EnvKey: envauth.EnvGitLabToken},
		{ID: "old-codex", Type: "ai", Provider: "codex", Name: "Codex", EnvKey: envauth.EnvCodexAuthFile},
		{ID: "old-ssh-hosts", Purpose: "ssh", Type: "ssh", SecretKind: "ssh_known_hosts", SecretRevision: 1, Name: "Retired hosts", EnvKey: envauth.EnvGitSSHKnownHosts},
		{ID: "unknown-domain", Purpose: "old-purpose", Type: "custom", SecretKind: "token", SecretRevision: 1, Name: "Old purpose", EnvKey: "ANOTHER_OLD_TOKEN"},
	}
	for i := range rows {
		rows[i].Enabled, rows[i].ValueEnc = true, ciphertext
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	var before []credentialtest.Record
	if err := db.Order("id").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		listed, err := s.List()
		if err != nil || len(listed) != 0 {
			t.Fatal("old credentials appeared in the current store")
		}
		if len(s.ResolveReferences()) != 0 || len(s.CredentialEnvKeys()) != 0 {
			t.Fatal("old credentials entered runtime substitutions")
		}
		for _, row := range rows {
			checkObsoleteCredential(t, s, row)
		}
	}
	if _, err := modelcatalog.NewConnections(db).Resolve("cursor", modelrouting.Binding{Kind: "platform", CredentialID: "old-slot", ModelID: "auto"}); err == nil {
		t.Fatal("model binding resolved an obsolete credential slot")
	}
	if _, err := modelcatalog.NewConnections(db).Create(modelconfigtest.CredentialConnection("old-model")); err == nil {
		t.Fatal("model connection accepted incomplete credential metadata")
	}
	if _, err := s.ReadCodexLogin("old-codex"); err == nil {
		t.Fatal("login refresh read an old credential")
	}
	var after []credentialtest.Record
	if err := db.Order("id").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("reads or rejected operations migrated the stored metadata/ciphertext")
	}
	created, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Cursor", Value: "synthetic-current-key"})
	if err != nil {
		t.Fatal("hidden old slots blocked a current alias")
	}
	if _, value, ok := s.ResolveSelectedValue(created.ID); !ok || value != "synthetic-current-key" {
		t.Fatal("current credential did not resolve")
	}
	listed, err := s.List()
	if err != nil || len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatal("list mixed current credentials with old slots")
	}
}

func checkObsoleteCredential(t *testing.T, s *credential.Service, row credentialtest.Record) {
	t.Helper()
	if _, err := s.Get(row.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatal("old credential was readable")
	}
	if _, _, ok := s.ResolveSelectedValue(row.ID); ok {
		t.Fatal("old credential secret was resolved")
	}
	if _, ok := s.ResolveGitValue(row.ID); ok {
		t.Fatal("old Git credential was resolved")
	}
	if _, err := s.Update(row.ID, credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Value: "synthetic-replacement"}); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatal("update converted an old credential")
	}
	if err := s.Clear(row.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatal("clear rewrote an old credential")
	}
	if err := s.Revoke(row.ID); !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		t.Fatal("revoke rewrote an old credential")
	}
}

func TestCredentialCreateRequiresPurposeWithoutInferringType(t *testing.T) {
	credentialtest.SetKey(t)
	s := lifecycletest.NewCredentialService(databasetest.TemporarySQLite(t), modelconfig.DeleteConnectionsForCredential)
	for _, kind := range []string{"", "ai", "git", "ssh", "mcp", "custom"} {
		if _, err := s.Create(credentialapi.CredentialInput{Type: models.CredentialType(kind), Provider: "github", Name: "Old input", Value: "synthetic"}); !errors.Is(err, credentialapi.ErrCredentialPurpose) {
			t.Fatalf("type-only %q input did not require purpose", kind)
		}
	}
	if _, err := s.Create(credentialapi.CredentialInput{Purpose: "tool_auth", Provider: "cursor", Name: "Missing tool", Value: "synthetic"}); !errors.Is(err, credentialapi.ErrCredentialPurpose) {
		t.Fatal("provider was treated as a missing toolId")
	}
}

func TestCurrentCredentialCreateNormalizesProviderBeforeIssuerDefault(t *testing.T) {
	credentialtest.SetKey(t)
	for _, input := range []credentialapi.CredentialInput{
		{Purpose: "custom", Provider: " vault ", EnvKey: "VAULT_TOKEN", Name: "Vault"},
		{Purpose: "mcp", Provider: " gateway ", EnvKey: "MCP_TOKEN", Name: "MCP"},
		{Purpose: "model_api", Provider: " openai ", Name: "Model API"},
		{Purpose: "git", Provider: " gitlab ", Name: "GitLab"},
		{Purpose: "ssh", Provider: " ssh ", Name: "SSH"},
	} {
		t.Run(string(input.Purpose), func(t *testing.T) {
			service := lifecycletest.NewCredentialService(databasetest.TemporarySQLite(t), modelconfig.DeleteConnectionsForCredential)
			input.Value = "synthetic-current-secret"
			created, err := service.Create(input)
			if err != nil {
				t.Fatal("explicit current credential could not be created")
			}
			loaded, err := service.Get(created.ID)
			if err != nil || loaded.Provider == input.Provider || loaded.Issuer != loaded.Provider {
				t.Fatal("new credential was not readable with normalized provider metadata")
			}
			listed, err := service.List()
			if err != nil || len(listed) != 1 || listed[0].ID != created.ID {
				t.Fatal("new credential disappeared from the current list")
			}
			if _, value, ok := service.ResolveSelectedValue(created.ID); !ok || value != input.Value {
				t.Fatal("new credential could not be resolved")
			}
		})
	}
}
