package projects

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func (s *Service) checkoutSource(ctx context.Context, project store.Project, t store.TaskSpace) (store.TaskSpace, error) {
	if t.Kind != workspaceapi.WorkspaceIsolated {
		return s.space(ctx, project, t.SourceSpaceID)
	}
	source, err := s.store.SnapshotOrigin(ctx, project.ID, t.SourceSpaceID)
	return source, lookupError(err)
}

// The newest removed checkout can identify a base clone after its last
// live selection is released. Current project bindings always take priority.
func (s *Service) snapshotBases(ctx context.Context, project store.Project, in *worktree.CheckoutInput) error {
	retained, err := s.store.RetainedTrees(ctx, project.ID)
	if err != nil {
		return err
	}
	in.BaseURLs = make(map[string]string, len(project.Repos))
	for _, repo := range project.Repos {
		in.BaseURLs[repo.RepoDirName] = repo.RepoURL
	}
	for _, tree := range retained {
		if _, known := in.BaseURLs[tree.RepoDir]; known {
			continue
		}
		if tree.URL != "" {
			in.BaseURLs[tree.RepoDir] = tree.URL
		} else {
			// Older receipts can only prove ownership through a detached worktree.
			in.RetainedBases = append(in.RetainedBases, tree)
		}
	}
	return nil
}

// Checkout and publish the complete copy under one reservation. An isolated
// session must never start on a partial checkout or run setup over the copy.
func (s *Service) prepareSnapshot(ctx context.Context, project store.Project, source store.TaskSpace, t *store.TaskSpace, sb worktree.Checkout) (api.Space, error) {
	snapshot := worktree.SnapshotInput{Members: []worktree.CheckoutInput{}}
	input := worktree.CheckoutInput{Tree: worktree.Tree{SpaceID: t.ID}, Snapshot: &snapshot,
		VerifyOnly: source.DeletedAt.Valid || source.RemovalID != ""}
	if source.ID != project.DefaultSpaceID {
		snapshot.Source = source.ID
	} else if err := s.snapshotBases(ctx, project, &input); err != nil {
		return api.Space{}, err
	}
	for _, r := range t.Repos {
		in, err := s.checkout(project, source, *t, r)
		if err != nil {
			return api.Space{}, err
		}
		snapshot.Members = append(snapshot.Members, in)
	}
	err := s.store.Checkout(ctx, t, "", func(ctx context.Context, _ store.CheckoutBinding) {
		result, err := sb.PrepareWorktree(ctx, input)
		if err != nil || result.Error != "" || len(result.Members) != len(t.Repos) {
			reason := result.Error
			if reason == "snapshotChanged" {
				reason = checkoutFailed
			} else if reason == "" {
				reason = checkoutUnavailable
			}
			markSnapshotFailure(t, reason, result.ErrorPath)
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

func markSnapshotFailure(t *store.TaskSpace, reason, path string) {
	if reason != api.NestedRepository {
		markPending(t, nil, reason)
		return
	}
	// The entire snapshot failed, but only the offending member contains
	// the nested repository.
	markPending(t, nil, checkoutFailed)
	for i := range t.Repos {
		r := &t.Repos[i]
		if strings.HasPrefix(path, r.RepoDirName+"/") {
			r.Error, r.ErrorPath = reason, path
			return
		}
	}
}
