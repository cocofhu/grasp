package clicatalog

import "testing"

func TestMemoryFileOnlyForToolsWithoutUserAgentsMD(t *testing.T) {
	want := map[Backend]string{BackendClaudeCode: "CLAUDE.md", BackendCodeBuddy: "CODEBUDDY.md"}
	for _, backend := range append(Backends(), BackendUnset, "unknown") {
		if got := MemoryFile(backend); got != want[backend] {
			t.Fatalf("MemoryFile(%q) = %q, want %q", backend, got, want[backend])
		}
	}
	if got := MemoryFile(" claude_code "); got != "CLAUDE.md" {
		t.Fatalf("MemoryFile ignores surrounding spaces: got %q", got)
	}
}
