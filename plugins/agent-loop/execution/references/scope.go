package references

import (
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

// SessionReferenceScope is the reference scope of session id for its owner.
func (s *Service) SessionReferenceScope(id, user string) (chatref.ReferenceScope, error) {
	row, err := s.records.Require(id, user)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return newConversationReferenceScope(row.ID, row.UserID, row.AgentName, row.Repos), nil
}
