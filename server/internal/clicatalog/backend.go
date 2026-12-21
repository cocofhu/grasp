package clicatalog

import (
	"maps"
	"slices"
	"strings"
)

// Backend identifies the ACP CLI bridge an Agent binds to.
//
//grasp:enum
type Backend string

const (
	BackendUnset           Backend = ""
	BackendCursor          Backend = "cursor"
	BackendClaudeCode      Backend = "claude_code"
	BackendCodeBuddy       Backend = "codebuddy"
	BackendTrae            Backend = "trae"
	BackendOpenCode        Backend = "opencode"
	BackendCodex           Backend = "codex"
	BackendDeepSeekHarness Backend = "deepseek_harness"
	BackendKimiCode        Backend = "kimi_code"
)

type toolDefaults struct {
	configRoot, runtimeLabel string
}

func defaultsFor(backend Backend) toolDefaults {
	if options, ok := codingToolDefaults[backend]; ok {
		return options
	}
	return codingToolDefaults[BackendCursor]
}

// NormalizeBackend returns a known trimmed backend, or BackendUnset.
func NormalizeBackend(raw string) Backend {
	b := Backend(strings.TrimSpace(raw))
	if _, ok := codingToolDefaults[b]; ok {
		return b
	}
	return BackendUnset
}

// Backends returns the backend identifiers from the coding tool catalog.
func Backends() []Backend {
	return slices.Sorted(maps.Keys(codingToolDefaults))
}

// DefaultConfigRoot returns the backend's standard sandbox directory.
func DefaultConfigRoot(backend Backend) string {
	return defaultsFor(NormalizeBackend(string(backend))).configRoot
}

// RuntimeLabel is the runtime name that the sandbox reports for a backend.
func RuntimeLabel(backend Backend) string {
	return defaultsFor(backend).runtimeLabel
}

// MemoryFile returns the user memory file that must import AGENTS.md for a
// backend that does not read a user-level AGENTS.md, or "" for other backends.
func MemoryFile(backend Backend) string {
	switch NormalizeBackend(string(backend)) {
	case BackendClaudeCode:
		return "CLAUDE.md"
	case BackendCodeBuddy:
		return "CODEBUDDY.md"
	default:
		return ""
	}
}
