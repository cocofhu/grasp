package app

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

// A second controller waits outside the transaction. A dead first writer
// leaves an unavailable baseline. Never sample it again after edits start.
func (s *Service) awaitBaseline(ctx context.Context, scope changesapi.Scope) (store.WorkspaceChangeBaseline, error) {
	for delay := 10 * time.Millisecond; ; delay = min(250*time.Millisecond, 2*delay) {
		var row store.WorkspaceChangeBaseline
		err := s.scoped(s.db.For(ctx).WithContext(ctx), scope).Take(&row).Error
		if err == nil {
			if !row.Capturing {
				return row, nil
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(delay):
				continue
			}
		}
		// Even a timeout inside the read must fence a late initial sampler.
		_, abandonErr := s.finishInitial(ctx, scope, &store.WorkspaceChangeBaseline{})
		return row, errors.Join(err, abandonErr)
	}
}

// Finalization and abandonment race on the same flag. Late Git replies
// cannot publish an initial tree after another controller has given up.
func (s *Service) finishInitial(ctx context.Context, scope changesapi.Scope, row *store.WorkspaceChangeBaseline) (bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	result := s.scoped(s.db.For(ctx).WithContext(ctx).Model(&store.WorkspaceChangeBaseline{}), scope).
		Where("capturing = ?", true).Select("Capturing", "Trees").Updates(row)
	return result.RowsAffected == 1, result.Error
}

// Reserve before asking Git for the tree. Database ordering works across
// processes even if the machines' wall clocks disagree.
func (s *Service) reserveCapture(ctx context.Context, scope changesapi.Scope) (int64, error) {
	var row store.WorkspaceChangeBaseline
	err := s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.owners.LockSpace(tx, scope.SpaceID); err != nil {
			return err
		}
		if err := s.scoped(tx.Model(&store.WorkspaceChangeBaseline{}), scope).UpdateColumn("revision", gorm.Expr("revision + 1")).Error; err != nil {
			return err
		}
		return s.scoped(tx, scope).Select("revision").Take(&row).Error
	})
	return row.Revision, err
}
