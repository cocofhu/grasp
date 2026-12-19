package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/cocofhu/grasp/internal/filestore"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func baselinePin(scope api.Scope, directory string) string {
	key := fmt.Sprintf("%s/%s/%d/%s", scope.Kind, scope.OwnerID, scope.Generation, directory)
	return fmt.Sprintf("refs/grasp/changes/%x", sha256.Sum256([]byte(key)))
}

func (s *Service) saveBaseline(ctx context.Context, scope api.Scope, row *store.WorkspaceChangeBaseline) error {
	return s.publishBaseline(ctx, scope, row, "")
}

func (s *Service) publishBaseline(ctx context.Context, scope api.Scope, row *store.WorkspaceChangeBaseline, archiveID string) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.owners.LockSpace(tx, scope.OwnerID); err != nil {
			return err
		}
		var live store.WorkspaceChangeBaseline
		if err := s.scoped(tx, scope).Take(&live).Error; err != nil {
			return err
		}
		if live.ArchiveID != "" && row.ArchiveID != live.ArchiveID {
			return api.ErrUnavailable
		}
		for name, tree := range live.Trees {
			incoming := row.Trees[name]
			if incoming.Ref != tree.Ref || tree.Pack != "" && tree.Pack != incoming.Pack {
				return api.ErrUnavailable
			}
		}
		res := s.scoped(tx.Model(&store.WorkspaceChangeBaseline{}), scope).Select("Trees", "ArchiveID").Updates(row)
		if res.Error != nil || archiveID == "" {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Delete(&store.WorkspaceChangeGarbage{ID: archiveID}).Error
	})
}

func (s *Service) archiveBaseline(ctx context.Context, sb treeReader, scope api.Scope, row *store.WorkspaceChangeBaseline) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	release, err := s.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	store, err := filestore.FromDB(s.db.Connection())
	if err != nil {
		return err
	}
	archiveID := uuid.NewString()
	archiveCtx, err := s.stageArchive(ctx, archiveID)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			s.abandonArchive(ctx, archiveID)
		}
	}()
	var failures []error
	var publishedPack bool
	for _, repo := range scope.Repos {
		dir := directory(repo)
		tree := row.Trees[dir]
		if tree.Ref == "" || tree.Pack != "" {
			continue
		}
		query := sandbox.WorkspaceTreeQuery{Directory: dir, From: tree.Ref}
		pack, err := sb.ExportWorkspaceTree(ctx, query)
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

func (s *Service) recoverBaseline(ctx context.Context, sb treeReader, scope api.Scope, before api.Trees, queries []sandbox.WorkspaceTreeQuery, raw []sandbox.WorkspaceTreeChanges) {
	var retry []sandbox.WorkspaceTreeQuery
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

func (s *Service) restoreBaseline(ctx context.Context, sb treeReader, scope api.Scope, query sandbox.WorkspaceTreeQuery, ref string) error {
	store, err := filestore.FromDB(s.db.Connection())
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

// extendBaseline compares newly available members against their checkout
// receipts, even when the first refresh is after the user's edits.
func (s *Service) extendBaseline(ctx context.Context, sb treeReader, scope api.Scope, row *store.WorkspaceChangeBaseline) error {
	missing := scope
	missing.Repos = nil
	for _, r := range scope.Repos {
		if _, ok := row.Trees[directory(r)]; !ok {
			missing.Repos = append(missing.Repos, r)
		}
	}
	if len(missing.Repos) == 0 || len(row.Trees) == 0 {
		return nil
	}
	added, err := s.capture(ctx, sb, missing, true, true)
	if err != nil {
		return err
	}
	if len(added) != len(missing.Repos) {
		return api.ErrUnavailable
	}
	for name, tree := range added {
		row.Trees[name] = tree
	}
	if err := s.saveBaseline(ctx, scope, row); err != nil {
		return err
	}
	s.report(scope, s.archiveBaseline(ctx, sb, missing, row))
	return nil
}
