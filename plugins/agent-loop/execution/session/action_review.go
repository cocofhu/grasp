package session

import (
	"context"
	"errors"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

// DecideActionReview checks the owner and the addressed retired turn. A
// decision never changes the transcript or attempts to repeat the operation.
func (s *Service) DecideActionReview(ctx context.Context, id, user, turnID string, choice conversationturn.ReviewChoice) (bool, error) {
	if _, err := s.requireWritable(id, user); err != nil {
		return false, err
	}
	if err := s.authorize(ctx, user); err != nil {
		return false, err
	}
	changed, err := s.runtime.PendingStore().DecideReview(ctx, id, turnID, choice, func(txCtx context.Context) error {
		if err := s.LockSession(txCtx, id); err != nil {
			return err
		}
		row, err := s.LoadContext(txCtx, id)
		if err != nil {
			return err
		}
		if row.UserID != user || row.WorkspaceDeleted {
			return turnqueue.ErrQueueReplaced
		}
		return nil
	})
	if errors.Is(err, turnqueue.ErrQueueReplaced) {
		return false, apperr.Wrap(err, http.StatusConflict, apperr.RequestConflict, "review changed", nil)
	}
	if changed && choice == conversationturn.ReviewContinue {
		s.runtime.ResumeReviewedQueue(id)
	}
	return changed, err
}
