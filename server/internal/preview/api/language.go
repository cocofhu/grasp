package api

import "github.com/cocofhu/grasp/internal/lang"

// SandboxLanguage resolves the language of the Agent bound to a preview sandbox.
type SandboxLanguage func(solo bool, threadID, runID, nodeID string) lang.Tag

// Resolve returns the default language when no lookup is wired.
func (lookup SandboxLanguage) Resolve(solo bool, threadID, runID, nodeID string) lang.Tag {
	if lookup == nil {
		return lang.Default
	}
	return lookup(solo, threadID, runID, nodeID)
}
