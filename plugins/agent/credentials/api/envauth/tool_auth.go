package envauth

import (
	"slices"
	"strings"
)

// ToolAuth describes the installation credential accepted by one coding tool.
type ToolAuth struct {
	EnvironmentKey string
	// RuntimeKey is empty for a credential that is written as a file.
	RuntimeKey   string
	DefaultKind  string
	allowedKinds []string
}

func (t ToolAuth) AllowsSecretKind(kind string) bool {
	return slices.Contains(t.allowedKinds, kind)
}

// ToolAuthFor expects a canonical product backend ID.
func ToolAuthFor(id string) (ToolAuth, bool) {
	c, ok := codingToolAuth[id]
	return c, ok
}

// ToolCredentialEnvKey includes the existing credential-provider aliases.
func ToolCredentialEnvKey(provider string) string {
	if id := codingToolCredentialAliases[provider]; id != "" {
		provider = id
	}
	return codingToolAuth[provider].EnvironmentKey
}

// AllowsPlatformToolAuth reports whether a canonical tool ID accepts a platform credential.
func AllowsPlatformToolAuth(toolID string) bool {
	return codingToolPlatformAuth[strings.TrimSpace(toolID)]
}
