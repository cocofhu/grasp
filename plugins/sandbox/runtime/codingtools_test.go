package runtime

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestCodingToolRuntimeDefaultsAreStable(t *testing.T) {
	tests := []struct {
		backend                                 clicatalog.Backend
		configRoot, label, workspaceKey, cliKey string
	}{
		{clicatalog.BackendCursor, "/root/.cursor", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
		{clicatalog.BackendClaudeCode, "/root/.claude", "claude-stream-json", "GRASP_CLAUDE_API_KEY", "ANTHROPIC_API_KEY"},
		{clicatalog.BackendCodeBuddy, "/root/.codebuddy", "codebuddy-stream-json", "GRASP_CODEBUDDY_API_KEY", "CODEBUDDY_API_KEY"},
		{clicatalog.BackendTrae, "/root/.trae", "trae-acp", "GRASP_TRAE_API_KEY", "TRAECLI_PERSONAL_ACCESS_TOKEN"},
		{clicatalog.BackendOpenCode, "/root/.config/opencode", "opencode-serve", "GRASP_OPENCODE_API_KEY", "OPENCODE_API_KEY"},
		{clicatalog.BackendCodex, "/root/.codex", "codex-app-server", "GRASP_CODEX_AUTH_JSON", ""},
		{clicatalog.BackendDeepSeekHarness, "/root/.dsh", "dsh-acp", "GRASP_DEEPSEEK_API_KEY", "DEEPSEEK_API_KEY"},
		{clicatalog.BackendKimiCode, "/root/.kimi-code", "kimi-code-acp", "GRASP_KIMI_CODE_API_KEY", "KIMI_CODE_API_KEY"},
		{" unknown ", "/root/.cursor", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
		// Only the configuration-root lookup trims the backend.
		{" trae ", "/root/.trae", "cursor-sdk", "GRASP_CURSOR_API_KEY", "CURSOR_API_KEY"},
	}
	for _, tt := range tests {
		if root, label, spec := clicatalog.DefaultConfigRoot(tt.backend), clicatalog.RuntimeLabel(tt.backend), authSpecFor(tt.backend); root != tt.configRoot || label != tt.label || spec.credKey != tt.workspaceKey || spec.cliKey != tt.cliKey {
			t.Errorf("%q config root %q, runtime %q, auth %+v, want %q, %q, %q, %q", tt.backend, root, label, spec, tt.configRoot, tt.label, tt.workspaceKey, tt.cliKey)
		}
	}
}
