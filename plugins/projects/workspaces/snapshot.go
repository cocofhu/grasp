package projects

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func (s *Service) checkoutSource(ctx context.Context, project store.Project, t store.TaskSpace) (store.TaskSpace, error) {
	if t.Kind != models.WorkspaceIsolated {
		return s.space(ctx, project, t.SourceSpaceID)
	}
	source, err := s.store.SnapshotOrigin(ctx, project.ID, t.SourceSpaceID)
	return source, lookupError(err)
}

// Checkout and publish the complete copy under one reservation. An isolated
// session must never start on a partial checkout or run setup over the copy.
func (s *Service) prepareSnapshot(ctx context.Context, project store.Project, source store.TaskSpace, t *store.TaskSpace, sb worktree.Checkout) (api.Space, error) {
	snapshot := worktree.SnapshotInput{Members: []worktree.CheckoutInput{}}
	if source.ID != project.DefaultSpaceID {
		snapshot.Source = source.ID
	}
	for _, r := range t.Repos {
		in, err := s.checkout(project, source, *t, r)
		if err != nil {
			return api.Space{}, err
		}
		snapshot.Members = append(snapshot.Members, in)
	}
	err := s.store.Checkout(ctx, t, "", func(ctx context.Context, _ store.CheckoutBinding) {
		result, err := sb.PrepareWorktree(ctx, worktree.CheckoutInput{
			Tree: worktree.Tree{SpaceID: t.ID}, Snapshot: &snapshot,
			VerifyOnly: source.DeletedAt.Valid || source.RemovalID != "",
		})
		if err != nil || result.Error != "" || len(result.Members) != len(t.Repos) {
			reason := result.Error
			if reason == "snapshotChanged" {
				reason = checkoutFailed
			} else if reason == "" {
				reason = checkoutUnavailable
			}
			markPending(t, nil, reason)
			t.Ready = false
			return
		}
		for i, member := range result.Members {
			applyCheckoutResult(&t.Repos[i], snapshot.Members[i].Tree, member)
		}
		t.Ready = len(t.Repos) == 0 || complete(t)
	})
	return spaceView(*t), err
}
