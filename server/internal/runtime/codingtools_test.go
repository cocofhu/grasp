package runtime

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestCodingToolRuntimeDefaultsAreStable(t *testing.T) {
	tests := []struct {
		backend                                 models.AcpBackend
		configRoot, label, workspaceKey, cliKey string
	}{
		{models.AcpBackendCursor, "/root/.cursor", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
		{models.AcpBackendClaudeCode, "/root/.claude", "claude-stream-json", "GRASP_CLAUDE_API_KEY", "ANTHROPIC_API_KEY"},
		{models.AcpBackendCodeBuddy, "/root/.codebuddy", "codebuddy-stream-json", "GRASP_CODEBUDDY_API_KEY", "CODEBUDDY_API_KEY"},
		{models.AcpBackendTrae, "/root/.trae", "trae-acp", "GRASP_TRAE_API_KEY", "TRAECLI_PERSONAL_ACCESS_TOKEN"},
		{models.AcpBackendOpenCode, "/root/.config/opencode", "opencode-serve", "GRASP_OPENCODE_API_KEY", "OPENCODE_API_KEY"},
		{models.AcpBackendCodex, "/root/.codex", "codex-app-server", "GRASP_CODEX_AUTH_JSON", ""},
		{models.AcpBackendDeepSeekHarness, "/root/.dsh", "dsh-acp", "GRASP_DEEPSEEK_API_KEY", "DEEPSEEK_API_KEY"},
		{models.AcpBackendKimiCode, "/root/.kimi-code", "kimi-code-acp", "GRASP_KIMI_CODE_API_KEY", "KIMI_CODE_API_KEY"},
		{" unknown ", "/root/.cursor", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
		// Only the configuration-root lookup trims the backend.
		{" trae ", "/root/.trae", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
	}
	for _, tt := range tests {
		if root, label, spec := DefaultConfigRoot(tt.backend), AgentRuntimeLabel(tt.backend), authSpecFor(tt.backend); root != tt.configRoot || label != tt.label || spec.credKey != tt.workspaceKey || spec.cliKey != tt.cliKey {
			t.Errorf("%q config root %q, runtime %q, auth %+v, want %q, %q, %q, %q", tt.backend, root, label, spec, tt.configRoot, tt.label, tt.workspaceKey, tt.cliKey)
		}
	}
}
