package services

import (
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// Text the platform stores on a Solo session or a sandbox renders in the
// language of the Agent it serves.

// maxFailureText bounds a failure stored on a record.
const maxFailureText = 500

// failureText renders err for a record stored in language l.
func failureText(l lang.Tag, err error) string {
	if err == nil {
		return ""
	}
	s := prompts.Message(l, err)
	if len(s) <= maxFailureText {
		return s
	}
	n := maxFailureText
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (s *SandboxService) soloLanguage(row *sandboxapi.Resident) lang.Tag {
	return s.agentLanguage(sandboxapi.AgentLanguageScope{Solo: true, ThreadID: row.ThreadID})
}

func (s *SandboxService) rowLanguage(row *sandboxapi.Resident) lang.Tag {
	return s.agentLanguage(sandboxapi.AgentLanguageScope{
		Solo: row.Purpose == models.SandboxPurposeSolo, ThreadID: row.ThreadID, RunID: row.RunID, NodeID: row.NodeID,
	})
}

// Language is the language of the Agent sandbox id serves.
func (s *SandboxService) Language(id uint) lang.Tag {
	scope, err := sandboxrecords.NewRecords(s.db).AgentLanguageScope(id)
	if err != nil {
		return lang.Default
	}
	return s.agentLanguage(scope)
}
