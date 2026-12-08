package services

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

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
