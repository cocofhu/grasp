package store

import (
	"context"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// FindMessages reads only content, which is file-backed and cannot be matched
// with SQL LIKE. Bound the number of file reads independently of the hit count.
func (s *Records) FindMessages(ctx context.Context, sessions []string, query, cursor string) (transcript.SearchPage, error) {
	page := transcript.SearchPage{Matches: []transcript.MessageMatch{}}
	terms := strings.Fields(strings.ToLower(query))
	if len(sessions) == 0 || len(terms) == 0 {
		return page, nil
	}
	const size = 100
	db := s.db.For(ctx).WithContext(ctx)
	q := publishedMessages(db).Where("session_id IN ? AND role IN ?", sessions,
		[]messageapi.ConversationMessageRole{messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageRoleAssistant})
	if cursor != "" {
		var anchor conversationschema.ConversationMessage
		if err := q.Session(&gorm.Session{}).Select("id", "sequence").Where("id = ?", cursor).Limit(1).Find(&anchor).Error; err != nil || anchor.ID != cursor {
			return page, err
		}
		q = q.Where("sequence < ?", anchor.Sequence)
	}
	var rows []conversationschema.ConversationMessage
	if err := q.Select("session_id", "id", "content").Order("sequence DESC").Limit(size + 1).Find(&rows).Error; err != nil {
		return page, err
	}
	if len(rows) > size {
		rows = rows[:size]
		page.NextCursor = rows[size-1].ID
	}
	for _, row := range rows {
		if snippet := matchSnippet(row.Content, terms); snippet != "" {
			page.Matches = append(page.Matches, transcript.MessageMatch{SessionID: row.SessionID, MessageID: row.ID, Snippet: snippet})
		}
	}
	return page, nil
}

func matchSnippet(content string, terms []string) string {
	lower := strings.ToLower(content)
	first := len(lower)
	for _, term := range terms {
		pos := strings.Index(lower, term)
		if pos < 0 {
			return ""
		}
		first = min(first, pos)
	}
	// Lowercasing can change the byte length of a character.
	offset := utf8.RuneCountInString(lower[:first])
	text := []rune(content)
	start := max(0, offset-24)
	end := min(len(text), start+120)
	snippet := strings.Join(strings.Fields(string(text[start:end])), " ")
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(text) {
		snippet += "…"
	}
	return snippet
}
