package envauth

import (
	"slices"
	"testing"
)

func TestCodingToolSecretOrder(t *testing.T) {
	keys := []string{
		"GRASP_CURSOR_API_KEY", "GRASP_CLAUDE_API_KEY", "GRASP_CODEBUDDY_API_KEY", "GRASP_TRAE_API_KEY",
		"GRASP_OPENCODE_API_KEY", "GRASP_CODEX_AUTH_JSON", "GRASP_DEEPSEEK_API_KEY", "GRASP_KIMI_CODE_API_KEY",
		"GITHUB_TOKEN", "GITLAB_TOKEN", "GIT_SSH_PRIVATE_KEY", "GIT_SSH_KNOWN_HOSTS",
		"CURSOR_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CODEBUDDY_API_KEY", "OPENAI_API_KEY",
		"CODEX_API_KEY", "GRASP_MODEL_API_KEY", "GRASP_MODEL_CONNECTION", "GRASP_MODEL_CREDENTIAL_ID",
		"TRAECLI_PERSONAL_ACCESS_TOKEN", "OPENCODE_API_KEY", "DEEPSEEK_API_KEY", "ACP_DEEPSEEK_API_KEY",
		"ACP_DEEPSEEK_HARNESS_API_KEY", "KIMI_CODE_API_KEY", "ACP_KIMI_CODE_API_KEY",
	}
	if got := SecretEnvKeys(); !slices.Equal(got, keys) {
		t.Fatalf("secret keys = %q, want %q", got, keys)
	}
	for i, key := range keys {
		if got, want := IsPlatformAuthEnvKey(key), i >= 12; got != want {
			t.Errorf("IsPlatformAuthEnvKey(%q) = %v, want %v", key, got, want)
		}
	}
}
