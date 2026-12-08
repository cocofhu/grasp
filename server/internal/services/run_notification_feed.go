package services

import (
	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
)

// TerminalRunsForNotifications reads the terminal inbox through the existing Run query.
func (s *RunService) TerminalRunsForNotifications() []runapi.NotificationRun {
	runs := s.List([]models.RunStatus{models.RunStatusCompleted, models.RunStatusFailed}, "", "started_at", "desc")
	out := make([]runapi.NotificationRun, len(runs))
	for i, run := range runs {
		out[i] = runapi.NotificationRun{
			ID: run.ID, Status: string(run.Status), Title: run.Title, WorkflowName: run.WorkflowName,
			StartedAt: run.StartedAt, CreatedAt: run.CreatedAt, DurationSec: run.DurationSec,
		}
	}
	return out
}
