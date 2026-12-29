package store

import (
	"regexp"
	"strings"
	"unicode"

	"gorm.io/gorm"

	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// Reject sensitive candidates before truncation. A partial credential is
// still unsuitable for sidebars, notifications and session search.
var privateTitle = regexp.MustCompile(`(?i)(?:\b(?:sk-|gh[pousr]_|github_pat_|glpat-|xox[baprs]-|AKIA|ASIA|AIza)[\w-]{8,}|\bBearer\s+\S+|-----BEGIN .*PRIVATE KEY-----|://\S+:\S+@|\b(?:api[_ -]?key|password|passwd|secret|token)["']?\s*[:=])`)

func automaticTitle(text string, firstSentence bool) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if line == "" || privateTitle.MatchString(line) || strings.ContainsRune(line, 0) {
		return ""
	}
	line = strings.Join(strings.Fields(line), " ")
	const limit = 60
	runes := []rune(line)
	for i, r := range runes {
		if firstSentence && (strings.ContainsRune("。！？", r) ||
			(strings.ContainsRune(".!?", r) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])))) {
			return string(runes[:i+1])
		}
		if i == limit-1 && len(runes) > limit {
			return strings.TrimSpace(string(runes[:i])) + "…"
		}
	}
	return line
}

// The caller holds the session lock. A withdrawn queue entry, context
// command or message replay never reaches this transition.
func applyFirstTitle(tx *gorm.DB, id, text string) error {
	title := automaticTitle(text, true)
	if title == "" {
		return nil
	}
	r := tx.Model(&conversationschema.ConversationAutoTitle{}).
		Where("session_id = ? AND has_text = ?", id, false).UpdateColumn("has_text", true)
	if r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	return tx.Model(&conversationschema.Conversation{}).Where("id = ?", id).UpdateColumn("title", title).Error
}

// Provider defaults are display placeholders, never a supplied subject.
const (
	openCodeDefaultTitle = "grasp"
	untitledSession      = "untitled"
)

// Retire the provisional title only for the binding that produced this
// result. Losing a race to a rename or a restart is a successful no-op.
func applyNativeTitle(tx *gorm.DB, id string, out conversationturn.TurnResult) error {
	if out.SessionTitle == "" || out.ChatID == "" {
		return nil
	}
	title := automaticTitle(out.SessionTitle, false)
	switch strings.ToLower(title) {
	case "", openCodeDefaultTitle, untitledSession, "new session", "new chat", "new conversation":
		return nil
	}
	current := tx.Model(&conversationschema.Conversation{}).Select("id").
		Where("id = ? AND chat_id = ? AND chat_version = ? AND workspace_deleted = ?", id, out.ChatID, out.ChatVersion, false)
	r := tx.Where("session_id IN (?)", current).Delete(&conversationschema.ConversationAutoTitle{})
	if r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	return tx.Model(&conversationschema.Conversation{}).Where("id = ?", id).UpdateColumn("title", title).Error
}
