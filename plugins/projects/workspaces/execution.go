package projects

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

// ExecutionOwner is for server-side resource routing. Do not use its return
// value as authority to edit project settings or read private conversations.
func (s *Service) ExecutionOwner(ctx context.Context, actor, projectID string) (string, error) {
	project, err := s.executionProject(ctx, actor, projectID, false, false)
	return project.Owner, err
}

func (s *Service) executionProject(ctx context.Context, actor, id string, lock, full bool) (store.Project, error) {
	if strings.TrimSpace(actor) == "" {
		return store.Project{}, unauthorized()
	}
	if strings.TrimSpace(id) == "" {
		return store.Project{}, invalid("project ID is required")
	}
	p, err := s.store.ExecutionProject(ctx, actor, id, lock, full)
	if err != nil {
		return store.Project{}, lookupError(err)
	}
	if s.activeAccount == nil {
		if p.Owner != actor {
			return store.Project{}, unavailable()
		}
	} else if s.activeAccount(ctx, actor) != nil || (actor != p.Owner && s.activeAccount(ctx, p.Owner) != nil) {
		return store.Project{}, lookupError(gorm.ErrRecordNotFound)
	}
	return p, nil
}

// CollaborationEnabled decides whether a new conversation in the project is
// shared. Publication calls this after LockSession in the same transaction.
func (s *Service) CollaborationEnabled(ctx context.Context, projectID string) (bool, error) {
	if s.activeAccount == nil {
		return false, nil
	}
	enabled, err := s.store.CollaborativeIDs(ctx, []string{projectID})
	return enabled[projectID], err
}

// SharedExecutionProjects is limited to grants from other project owners.
// Callers still need to restrict results to explicitly shared conversations.
func (s *Service) SharedExecutionProjects(ctx context.Context, actor string) (map[string]string, error) {
	rows, err := s.sharedRows(ctx, actor, true)
	out := make(map[string]string, len(rows))
	for _, p := range rows {
		out[p.ID] = p.Owner
	}
	return out, err
}

func (s *Service) sharedRows(ctx context.Context, actor string, executing bool) ([]store.SharedProject, error) {
	if actor == "" || s.activeAccount == nil {
		return nil, nil
	}
	rows, err := s.store.Shared(ctx, actor, executing)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	if s.activeAccount(ctx, actor) != nil {
		return nil, nil
	}
	owners := make(map[string]bool)
	allowed := rows[:0]
	for _, p := range rows {
		if _, ok := owners[p.Owner]; !ok {
			owners[p.Owner] = p.Owner != "" && s.activeAccount(ctx, p.Owner) == nil
		}
		if owners[p.Owner] {
			allowed = append(allowed, p)
		}
	}
	return allowed, nil
}
