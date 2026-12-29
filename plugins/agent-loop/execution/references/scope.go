package references

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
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

// LaunchConversationScope binds an explicit project selection to its execution
// owner, even when the owner is starting a side chat after revoking all grants.
func (s *Service) LaunchConversationScope(ctx context.Context, user, projectID string) (chatref.ReferenceScope, error) {
	if s.projects == nil {
		return chatref.ReferenceScope{}, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "project scope unavailable", nil)
	}
	owner, err := s.projects.ExecutionOwner(ctx, user, projectID)
	if err != nil {
		return chatref.ReferenceScope{}, err
	}
	return chatref.ReferenceScope{UserID: owner, SharedProjectID: projectID}, nil
}
