package references

import (
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

// SessionReferenceScope is the reference scope of session id for its owner.
func (s *Service) SessionReferenceScope(id, user string) (chatref.ReferenceScope, error) {
	access := s.records.Require
	if s.sessionAccess != nil {
		access = s.sessionAccess
	}
	row, err := access(id, user)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return referenceScopeOf(row), nil
}
