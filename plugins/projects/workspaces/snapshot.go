package projects

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func (s *Service) checkoutSource(ctx context.Context, project store.Project, t store.TaskSpace) (store.TaskSpace, error) {
	if t.SourceSpaceID == "" {
		return s.space(ctx, project, t.SourceSpaceID)
	}
	source, err := s.store.CheckoutOrigin(ctx, project.ID, t.SourceSpaceID)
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
	started := time.Now()
	snapshot := worktree.SnapshotInput{Members: []worktree.CheckoutInput{}}
	input := worktree.CheckoutInput{Tree: worktree.Tree{SpaceID: t.ID}, Snapshot: &snapshot,
		VerifyOnly: source.DeletedAt.Valid || source.RemovalID != ""}
	if source.ID != project.DefaultSpaceID {
		snapshot.Source = source.ID
	} else if err := s.snapshotBases(ctx, project, &input); err != nil {
		recordSnapshot(ctx, t, started, "resolve_bases", 0)
		return api.Space{}, err
	}
	for _, r := range t.Repos {
		in, err := s.checkout(project, source, *t, r)
		if err != nil {
			recordSnapshot(ctx, t, started, "resolve_repository", 0)
			return api.Space{}, err
		}
		snapshot.Members = append(snapshot.Members, in)
	}
	failure, memberIndex := "", 0
	err := s.store.Checkout(ctx, t, "", func(ctx context.Context, _ store.CheckoutBinding) {
		failure, memberIndex = "", 0
		result, err := sb.PrepareWorktree(ctx, input)
		if err != nil || result.Error != "" || len(result.Members) != len(t.Repos) {
			// Record the original cause before reducing it to a retry state.
			failure = snapshotReason(result, err, len(t.Repos))
			if failure == reasonBranchMismatch {
				memberIndex = result.BranchMismatchMember
			}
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
		if !t.Ready {
			failure = "member_incomplete"
		}
	})
	// Emit outside the transaction, including when saving progress failed.
	if err != nil && failure == "" {
		failure = "checkout_record"
	}
	if failure == "" && !t.Ready {
		failure = "member_incomplete"
	}
	recordSnapshot(ctx, t, started, failure, memberIndex)
	return spaceView(*t), err
}

const reasonBranchMismatch = "branch_mismatch"

// Only fixed classifications cross the sandbox logging boundary.
func snapshotReason(result worktree.CheckoutResult, err error, members int) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case err != nil:
		return "sandbox_request"
	case result.Error == checkoutUnsafeDirectory && result.BranchMismatchMember > 0 && result.BranchMismatchMember <= members:
		return reasonBranchMismatch
	}
	switch result.Error {
	case checkoutUnsafeDirectory:
		return "unsafe_directory"
	case api.NestedRepository:
		return "nested_repository"
	case "snapshotChanged":
		return "source_changed"
	case checkoutFailed:
		return "git_failed"
	case "branchConflict":
		return "branch_conflict"
	case "":
		return "member_count"
	default:
		return "checkout_failed"
	}
}

func recordSnapshot(ctx context.Context, t *store.TaskSpace, start time.Time, reason string, member int) {
	level, outcome := zerolog.InfoLevel, "ready"
	if reason != "" {
		level, outcome = zerolog.WarnLevel, "failed"
	} else {
		reason = "ok"
	}
	ev := log.Ctx(ctx).WithLevel(level).Str("event", "workspace.snapshot").Str("reason", reason).
		Str("outcome", outcome).Int64("cost_ms", time.Since(start).Milliseconds()).
		Int("members", len(t.Repos))
	if member > 0 && member <= len(t.Repos) {
		ev.Int("member_index", member)
	}
	ev.Msg("workspace snapshot")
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
