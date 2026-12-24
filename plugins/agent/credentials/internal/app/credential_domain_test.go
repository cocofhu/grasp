package app

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
)

func TestCredentialPurposesAndRevisionLifecycle(t *testing.T) {
	setCredentialKey(t)
	service := NewCredentialService(newTestDB(t), nil)
	for _, input := range []CredentialInput{
		{Type: "ai", Provider: "cursor", Name: "Missing purpose", Value: "s"},
		{Purpose: "unknown", Name: "Bad", Value: "s"},
		{Purpose: "model_api", ToolID: "opencode", Name: "Bad", Value: "s"},
		{Purpose: "model_api", EnvKey: "GLOBAL_KEY", Name: "Bad", Value: "s"},
		{Purpose: "model_api", Metadata: map[string]any{"model": "x"}, Name: "Bad", Value: "s"},
		{Purpose: "model_api", SecretKind: "login_file", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "opencode", SecretKind: "token", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "deepseek_harness", SecretKind: "token", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "kimi_code", SecretKind: "token", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "unknown", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "codex", SecretKind: "api_key", Name: "Bad", Value: "s"},
		{Purpose: "tool_auth", ToolID: "cursor", SecretKind: "ssh_private_key", Name: "Bad", Value: "s"},
		{Purpose: "git", SecretKind: "login_file", Name: "Bad", Value: "s"},
		{Purpose: "ssh", SecretKind: "api_key", Name: "Bad", Value: "s"},
		{Purpose: "ssh", SecretKind: "ssh_known_hosts", Name: "Retired hosts", Value: "s"},
	} {
		if _, err := service.Create(input); !errors.Is(err, ErrCredentialPurpose) {
			t.Fatalf("invalid domain input accepted: %+v %v", input, err)
		}
	}
	for _, input := range []CredentialInput{
		{Purpose: "model_api", Issuer: "custom", SecretKind: "token", Name: "Custom key", Value: "s"},
		{Purpose: "tool_auth", ToolID: "trae", Name: "Trae", Value: "s"},
		{Purpose: "tool_auth", ToolID: "opencode", Name: "OpenCode Zen", Value: "s"},
		{Purpose: "tool_auth", ToolID: "deepseek_harness", Name: "DeepSeek", Value: "s"},
		{Purpose: "tool_auth", ToolID: "kimi_code", Name: "Kimi", Value: "sk-kimi-test"},
		{Purpose: "git", Provider: "github", Name: "Repository", Value: "s"},
		{Purpose: "ssh", Name: "Private", Value: "s"},
	} {
		created, err := service.Create(input)
		if err != nil {
			t.Fatalf("valid domain input rejected: %+v %v", input, err)
		}
		if created.SecretRevision != 1 {
			t.Fatal("initial revision")
		}
		if _, err := service.Update(created.ID, CredentialInput{Purpose: "unknown"}); !errors.Is(err, ErrCredentialPurpose) {
			t.Fatal("purpose changed silently")
		}
		if _, err := service.Update(created.ID, CredentialInput{Name: created.Name}); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Update(created.ID, CredentialInput{Clear: true}); err != nil {
			t.Fatal(err)
		}
		cleared, err := service.Get(created.ID)
		if err != nil || cleared.Configured || cleared.SecretRevision != 2 {
			t.Fatalf("clear revision: %+v %v", cleared, err)
		}
	}
	for _, row := range []store.Credential{
		{Type: "ai", Provider: "anthropic"}, {Type: "ai", Provider: "codex"}, {Type: "ssh", EnvKey: "GIT_SSH_KNOWN_HOSTS"},
		{Type: "ai", Provider: "opencode", Metadata: map[string]any{"provider": "openrouter"}},
	} {
		purpose, _, _, kind := credentialDomain(row)
		if purpose != "" || kind != "" {
			t.Fatalf("domain was inferred from unstored attributes: %+v", row)
		}
	}
	if nextSecretRevision(1) != 2 {
		t.Fatal("rotation should advance the current secret revision")
	}
}

func TestCredentialWritesJoinCallerTransaction(t *testing.T) {
	setCredentialKey(t)
	service := NewCredentialService(newTestDB(t), nil)
	rollback := errors.New("rollback")
	var id string
	err := service.rows.Transaction(t.Context(), func(ctx context.Context) error {
		row, err := service.create(ctx, CredentialInput{Purpose: "git", Provider: "github", Name: "Repository", Value: "s"}, nil)
		if err != nil {
			return err
		}
		id = row.ID
		_, err = service.update(ctx, id, CredentialInput{Name: "Renamed"}, nil)
		if err != nil {
			return err
		}
		_, taken, err := service.credentialAliasTaken(ctx, row.EnvKey, "Renamed", "")
		if err != nil || !taken {
			t.Errorf("transaction cannot see alias, taken=%t err=%v", taken, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if _, err := service.Get(id); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("credential survived rollback: %v", err)
	}
}
