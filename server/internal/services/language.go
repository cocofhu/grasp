package services

import (
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"gorm.io/gorm"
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

// soloSessionLanguage is the language of Solo session id.
func soloSessionLanguage(db *gorm.DB, id string) lang.Tag {
	var row models.SoloSession
	if id == "" || db.Select("agent_language").First(&row, "id = ?", id).Error != nil {
		return lang.Default
	}
	return row.Language()
}

// sandboxLanguage is the language of the Agent a sandbox serves: its Solo
// session's, or its run node's. A run sandbox shared by several nodes uses
// the language they agree on.
func sandboxLanguage(db *gorm.DB, row *models.Sandbox) lang.Tag {
	if row.Purpose == models.SandboxPurposeSolo {
		return soloSessionLanguage(db, row.ThreadID)
	}
	var run models.Run
	if row.RunID == "" || db.Select("id", "graph").First(&run, "id = ?", row.RunID).Error != nil {
		return lang.Default
	}
	if row.NodeID == "" {
		return run.Graph.AgreedLanguage()
	}
	return run.Graph.NodeLanguage(row.NodeID)
}

func (s *SoloService) sessionLanguage(id string) lang.Tag { return soloSessionLanguage(s.db, id) }

func (s *SandboxService) soloLanguage(row *models.Sandbox) lang.Tag {
	return soloSessionLanguage(s.db, row.ThreadID)
}

func (s *SandboxService) rowLanguage(row *models.Sandbox) lang.Tag { return sandboxLanguage(s.db, row) }

// Language is the language of the Agent sandbox id serves.
func (s *SandboxService) Language(id uint) lang.Tag {
	var row models.Sandbox
	if s.db.Select("id", "purpose", "run_id", "node_id", "thread_id").First(&row, id).Error != nil {
		return lang.Default
	}
	return s.rowLanguage(&row)
}

// SandboxAgentLanguage is the language of the Agent that sb runs.
func (s *PreviewService) SandboxAgentLanguage(sb models.Sandbox) lang.Tag {
	if s == nil || s.db == nil {
		return lang.Default
	}
	return sandboxLanguage(s.db, &sb)
}
