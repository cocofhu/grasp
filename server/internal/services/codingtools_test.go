package services

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestCodingToolCredentialDefaultsAndKinds(t *testing.T) {
	key, token, file := models.CredentialSecretKindAPIKey, models.CredentialSecretKindToken, models.CredentialSecretKindLoginFile
	tests := []struct {
		id, envKey  string
		defaultKind models.CredentialSecretKind
		allowed     []models.CredentialSecretKind
	}{
		{"cursor", "GRASP_CURSOR_API_KEY", key, []models.CredentialSecretKind{key, token}},
		{"claude_code", "GRASP_CLAUDE_API_KEY", key, []models.CredentialSecretKind{key, token}},
		{"codebuddy", "GRASP_CODEBUDDY_API_KEY", key, []models.CredentialSecretKind{key, token}},
		{"trae", "GRASP_TRAE_API_KEY", token, []models.CredentialSecretKind{key, token}},
		{"opencode", "GRASP_OPENCODE_API_KEY", key, []models.CredentialSecretKind{key}},
		{"codex", "GRASP_CODEX_AUTH_JSON", file, []models.CredentialSecretKind{file}},
		{"deepseek_harness", "GRASP_DEEPSEEK_API_KEY", key, []models.CredentialSecretKind{key}},
		{"kimi_code", "GRASP_KIMI_CODE_API_KEY", key, []models.CredentialSecretKind{key}},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			for _, kind := range []models.CredentialSecretKind{models.CredentialSecretKindUnset, key, token, file, "unsupported"} {
				in := CredentialInput{Purpose: models.CredentialPurposeToolAuth, ToolID: tt.id, SecretKind: kind}
				want := kind
				if kind == models.CredentialSecretKindUnset {
					want = tt.defaultKind
				}
				allowed := false
				for _, item := range tt.allowed {
					allowed = allowed || want == item
				}
				err := normalizeCredentialDomainInput(&in)
				if allowed && (err != nil || in.SecretKind != want || defaultCredentialEnvKey(in) != tt.envKey) {
					t.Errorf("%q resolved to %q, %q, %v", kind, in.SecretKind, defaultCredentialEnvKey(in), err)
				}
				if !allowed && !errors.Is(err, ErrCredentialPurpose) {
					t.Errorf("%q got error %v, want %v", kind, err, ErrCredentialPurpose)
				}
			}
		})
	}
}
