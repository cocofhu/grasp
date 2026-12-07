package agents

import (
	"testing"

	"backend/internal/provider"
)

func TestCodingToolProductProvidersAreStable(t *testing.T) {
	tests := []struct {
		name          Name
		runtime, root string
		transport     provider.TransportKind
	}{
		{provider.Cursor, "cursor-sdk", "/root/.cursor", provider.LongLived},
		{provider.ClaudeCode, "claude-stream-json", "/root/.claude", provider.OneShot},
		{provider.CodeBuddy, "codebuddy-stream-json", "/root/.codebuddy", provider.OneShot},
		{provider.Trae, "trae-acp", "/root/.trae", provider.LongLived},
		{provider.OpenCode, "opencode-serve", "/root/.config/opencode", provider.LongLived},
		{provider.Codex, "codex-app-server", "/root/.codex", provider.LongLived},
		{provider.DeepSeekHarness, "dsh-acp", "/root/.dsh", provider.LongLived},
		{provider.KimiCode, "kimi-code-acp", "/root/.kimi-code", provider.LongLived},
	}
	for _, tt := range tests {
		p := Get(tt.name)
		if p.Name() != tt.name || p.Runtime() != tt.runtime || p.DefaultConfigRoot() != tt.root || p.Transport() != tt.transport {
			t.Errorf("%s got %s %s %s %v, want %s %s %s %v", tt.name, p.Name(), p.Runtime(), p.DefaultConfigRoot(), p.Transport(), tt.name, tt.runtime, tt.root, tt.transport)
		}
	}
}
