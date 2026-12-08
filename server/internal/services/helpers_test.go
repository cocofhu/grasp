package services

import "github.com/cocofhu/grasp/internal/lang"

func (s *NotificationService) List(username string) ([]NotificationItemDTO, error) {
	res, err := s.ListPage(username, "all", 1, 1<<31-1)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

func (s *SoloService) contextPreamble(sessionID, exceptMsgID, header string) string {
	text, _, _ := s.contextPreambleChecked(lang.ZH, sessionID, exceptMsgID, header, "", false)
	return text
}
