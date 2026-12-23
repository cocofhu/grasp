package session

import "github.com/cocofhu/grasp/kernel/i18n"

func (s *Service) contextPreamble(sessionID, exceptMsgID, header string) string {
	text, _, _ := s.contextPreambleChecked(i18n.ZH, sessionID, exceptMsgID, header, "", false)
	return text
}
