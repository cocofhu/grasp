package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

// Git stores refs/worktree inside each checkout's administrative directory.
// Removing that worktree also releases its pins, without touching siblings.
func baselinePin(scope changesapi.Scope, directory string) string {
	key := fmt.Sprintf("%s/%d/%s", scope.SpaceID, scope.Generation, directory)
	return fmt.Sprintf("refs/worktree/grasp/changes/%x", sha256.Sum256([]byte(key)))
}

func baselineQuery(scope changesapi.Scope, dir, start string) worktree.Query {
	return worktree.Query{Directory: dir, Pin: baselinePin(scope, dir), TreeOnly: true, From: start}
}

func (s *Service) saveBaseline(ctx context.Context, scope changesapi.Scope, row *store.WorkspaceChangeBaseline) error {
	return s.publishBaseline(ctx, scope, row, "")
}

func (s *Service) publishBaseline(ctx context.Context, scope changesapi.Scope, row *store.WorkspaceChangeBaseline, archiveID string) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.owners.LockSpace(tx, scope.SpaceID); err != nil {
			return err
		}
		var live store.WorkspaceChangeBaseline
		if err := s.scoped(tx, scope).Take(&live).Error; err != nil {
			return err
		}
		if live.ArchiveID != "" && row.ArchiveID != live.ArchiveID {
			return changesapi.ErrUnavailable
		}
		for name, tree := range live.Trees {
			incoming, present := row.Trees[name]
			if !present || incoming.Ref != tree.Ref || tree.Pack != "" && tree.Pack != incoming.Pack {
				return changesapi.ErrUnavailable
			}
		}
		res := s.scoped(tx.Model(&store.WorkspaceChangeBaseline{}), scope).Select("Trees", "ArchiveID").Updates(row)
		if res.Error != nil || archiveID == "" {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return publishArchive(tx, archiveID)
	})
}

func (s *Service) archiveBaseline(ctx context.Context, sb worktree.Snapshots, scope changesapi.Scope, row *store.WorkspaceChangeBaseline) error {
	// A transient export failure leaves a valid tree without a pack.
	// Retry that exact tree, without re-sampling an edited checkout.
	var pending []worktree.Query
	for _, repo := range scope.Repos {
		dir := directory(repo)
		if tree := row.Trees[dir]; tree.Ref != "" && tree.Pack == "" {
			pending = append(pending, worktree.Query{Directory: dir, From: tree.Ref})
		}
	}
	if len(pending) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	release, err := s.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	store, err := filestore.FromDB(s.db.For(ctx))
	if err != nil {
		return err
	}
	archiveID := uuid.NewString()
	var archiveCtx context.Context
	published := false
	defer func() {
		if archiveCtx != nil && !published {
			s.abandonArchive(ctx, archiveID)
		}
	}()
	var failures []error
	var publishedPack bool
	for _, query := range pending {
		dir := query.Directory
		tree := row.Trees[dir]
		pack, err := sb.ExportWorkspaceTree(ctx, query)
		// An unavailable tree has no stream to persist. Only create the
		// archive and cleanup record before writing the first actual pack.
		if err == nil && archiveCtx == nil {
			archiveCtx, err = s.stageArchive(ctx, archiveID)
			if err != nil {
				_ = pack.Close()
				return errors.Join(err, errors.Join(failures...))
			}
		}
		if err == nil {
			tree.Pack, _, err = store.PutBounded(archiveCtx, pack, filestore.Binary, s.maxPackBytes)
			_ = pack.Close()
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("archive baseline for %s: %w", dir, err))
			continue
		}
		if row.ArchiveID == "" {
			row.ArchiveID = archiveID
		}
		if row.ArchiveID != archiveID {
			tree.ArchiveID = archiveID
		}
		row.Trees[dir] = tree
		publishedPack = true
	}
	if publishedPack {
		// Keep completed packs if a later repository exhausted the transfer budget.
		commitCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		if err := s.publishBaseline(commitCtx, scope, row, archiveID); err != nil {
			failures = append(failures, err)
		} else {
			published = true
		}
	}
	return errors.Join(failures...)
}

func (s *Service) recoverBaseline(ctx context.Context, sb worktree.Snapshots, scope changesapi.Scope, before changesapi.Trees, queries []worktree.Query, raw []worktree.Diff) {
	var retry []worktree.Query
	var indexes []int
	for i, query := range queries {
		if !raw[i].Unavailable || query.To == "" || before[query.Directory].Pack == "" {
			continue
		}
		if err := s.restoreBaseline(ctx, sb, scope, query, before[query.Directory].Pack); err != nil {
			s.report(scope, fmt.Errorf("restore baseline for %s: %w", query.Directory, err))
			continue
		}
		retry = append(retry, query)
		indexes = append(indexes, i)
	}
	if len(retry) == 0 {
		return
	}
	recovered, err := sb.CompareWorkspaceTrees(ctx, retry)
	if err != nil {
		s.report(scope, err)
		return
	}
	for i, index := range indexes {
		raw[index] = recovered[i]
	}
}

func (s *Service) restoreBaseline(ctx context.Context, sb worktree.Snapshots, scope changesapi.Scope, query worktree.Query, ref string) error {
	store, err := filestore.FromDB(s.db.For(ctx))
	if err != nil {
		return err
	}
	pack, err := store.Open(ctx, ref)
	if err != nil {
		return err
	}
	defer func() { _ = pack.Close() }()
	query.Pin = baselinePin(scope, query.Directory)
	return sb.RestoreWorkspaceTree(ctx, query, pack)
}

// An initial member may already contain a draft. Keep an empty entry on
// partial failure so its checkout commit can never stand in for that draft.
// An entirely failed baseline stays empty and unavailable as a whole.
func initialTrees(queries []worktree.Query, trees changesapi.Trees) changesapi.Trees {
	if len(trees) > 0 && len(trees) < len(queries) {
		for _, q := range queries {
			if _, ok := trees[q.Directory]; !ok {
				trees[q.Directory] = changesapi.Tree{}
			}
		}
	}
	return trees
}

func comparisonQueries(scope changesapi.Scope, trees changesapi.Trees) ([]worktree.Query, error) {
	queries := make([]worktree.Query, 0, len(trees))
	matched := 0
	for _, repo := range scope.Repos {
		dir := directory(repo)
		if tree, present := trees[dir]; present {
			matched++
			if tree.Ref != "" {
				queries = append(queries, worktree.Query{Directory: dir})
			}
		}
	}
	if matched != len(trees) {
		return nil, changesapi.ErrUnavailable
	}
	return queries, nil
}

// extendBaseline adds only trees recovered from checkout receipts. Leave a
// missing start out of the baseline so the next capture retries it.
func (s *Service) extendBaseline(ctx context.Context, sb worktree.Snapshots, scope changesapi.Scope, row *store.WorkspaceChangeBaseline) error {
	if len(row.Trees) == 0 {
		return nil
	}
	var queries []worktree.Query
	for _, r := range scope.Repos {
		dir := directory(r)
		if _, ok := row.Trees[dir]; ok || r.BaseSHA == "" {
			continue
		}
		queries = append(queries, baselineQuery(scope, dir, r.BaseSHA))
	}
	if len(queries) == 0 {
		return nil
	}
	added, err := s.capture(ctx, sb, queries)
	if err != nil || len(added) == 0 {
		return err
	}
	maps.Copy(row.Trees, added)
	return s.saveBaseline(ctx, scope, row)
}
