package services

import (
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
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

// sessionLanguage is the language of Solo session id.
func (s *SoloService) sessionLanguage(id string) lang.Tag {
	var row models.SoloSession
	if s.db.Select("agent_language").First(&row, "id = ?", id).Error != nil {
		return lang.ZH
	}
	return row.Language()
}

// soloLanguage is the language of the Solo session row serves.
func (s *SandboxService) soloLanguage(row *models.Sandbox) lang.Tag {
	var session models.SoloSession
	if row.ThreadID == "" || s.db.Select("agent_language").First(&session, "id = ?", row.ThreadID).Error != nil {
		return lang.ZH
	}
	return session.Language()
}

// rowLanguage is the language of the Agent a sandbox serves: its Solo
// session's, or its run node's. A run sandbox shared by several nodes uses
// the language they agree on.
func (s *SandboxService) rowLanguage(row *models.Sandbox) lang.Tag {
	if row.Purpose == SandboxPurposeSolo {
		return s.soloLanguage(row)
	}
	var run models.Run
	if row.RunID == "" || s.db.Select("id", "graph").First(&run, "id = ?", row.RunID).Error != nil {
		return lang.ZH
	}
	if row.NodeID != "" {
		if n := run.Graph.FindNode(row.NodeID); n != nil {
			return n.EffectiveLanguage()
		}
		return lang.ZH
	}
	var agreed lang.Tag
	for _, n := range run.Graph.Nodes {
		if n.Type != "agent" {
			continue
		}
		if l := n.EffectiveLanguage(); agreed == "" {
			agreed = l
		} else if l != agreed {
			return lang.ZH
		}
	}
	return lang.OrDefault(agreed)
}

// Language is the language of the Agent sandbox id serves.
func (s *SandboxService) Language(id uint) lang.Tag {
	var row models.Sandbox
	if s.db.Select("id", "purpose", "run_id", "node_id", "thread_id").First(&row, id).Error != nil {
		return lang.ZH
	}
	return s.rowLanguage(&row)
}
