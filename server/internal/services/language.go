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

// sandboxLanguage is the language of the Agent a sandbox serves: its Solo
// session's, or its run node's. A run sandbox shared by several nodes uses
// the language they agree on.
func sandboxLanguage(db *gorm.DB, row *models.Sandbox, soloLanguage func(*gorm.DB, string) lang.Tag) lang.Tag {
	return sandboxLanguageFor(db, row.Purpose == models.SandboxPurposeSolo, row.ThreadID, row.RunID, row.NodeID, soloLanguage)
}

func sandboxLanguageFor(db *gorm.DB, solo bool, threadID, runID, nodeID string, soloLanguage func(*gorm.DB, string) lang.Tag) lang.Tag {
	if solo {
		return soloLanguage(db, threadID)
	}
	var run models.Run
	if runID == "" || db.Select("id", "graph").First(&run, "id = ?", runID).Error != nil {
		return lang.Default
	}
	if nodeID == "" {
		return run.Graph.AgreedLanguage()
	}
	return run.Graph.NodeLanguage(nodeID)
}

func (s *SandboxService) soloLanguage(row *models.Sandbox) lang.Tag {
	return s.soloResident.language(s.db, row.ThreadID)
}

func (s *SandboxService) rowLanguage(row *models.Sandbox) lang.Tag {
	return sandboxLanguage(s.db, row, s.soloResident.language)
}

// Language is the language of the Agent sandbox id serves.
func (s *SandboxService) Language(id uint) lang.Tag {
	var row models.Sandbox
	if s.db.Select("id", "purpose", "run_id", "node_id", "thread_id").First(&row, id).Error != nil {
		return lang.Default
	}
	return s.rowLanguage(&row)
}
