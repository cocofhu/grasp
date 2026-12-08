package services

import (
	"github.com/cocofhu/grasp/internal/lang"
)

// SandboxAgentLanguage is the language of the Agent that sb runs.
func (s *PreviewService) SandboxAgentLanguage(solo bool, threadID, runID, nodeID string) lang.Tag {
	if s == nil || s.db == nil {
		return lang.Default
	}
	return sandboxLanguageFor(s.db, solo, threadID, runID, nodeID, soloSessionLanguage)
}
