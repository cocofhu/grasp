package projects

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// SetAccessAudit connects the installation audit writer. Project mutations
// append their records inside the transaction that commits the change.
func (s *Service) SetAccessAudit(record func(context.Context, api.AccessEvent) error) {
	s.auditAccess = record
}

func (s *Service) recordAccess(ctx context.Context, event api.AccessEvent) error {
	if s.auditAccess == nil {
		return nil
	}
	return s.auditAccess(ctx, event)
}

// A rejected request has no committed mutation. Write independently after
// rollback, retaining only a valid project identifier and the real actor.
func (s *Service) auditRejection(ctx context.Context, actor, id, action, operation string) {
	if s.auditAccess == nil || actor == "" {
		return
	}
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		id = ""
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.recordAccess(work, api.AccessEvent{Actor: actor, ProjectID: id, Action: action, Failed: true, Operation: operation}); err != nil {
		log.Warn().Str("action", action).Msg("could not audit rejected project request")
	}
}
