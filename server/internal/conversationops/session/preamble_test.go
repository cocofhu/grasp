package session

import "github.com/cocofhu/grasp/internal/lang"

func (s *ConversationService) contextPreamble(sessionID, exceptMsgID, header string) string {
	text, _, _ := s.contextPreambleChecked(lang.ZH, sessionID, exceptMsgID, header, "", false)
	return text
}
