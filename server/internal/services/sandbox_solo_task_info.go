package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/reporting"
)

// TaskInfo summarizes the entire owned Solo session, including previous sandboxes.
func (s *SoloService) TaskInfo(ctx context.Context, id, user string) (reporting.SoloTaskInfo, error) {
	session, err := s.Require(id, user)
	if err != nil {
		return reporting.SoloTaskInfo{}, err
	}
	return reporting.ReadSoloTask(ctx, s.db, session.ID, session.UserID)
}
