package session

import (
	"context"
	"net/http"
	"slices"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Delete removes a closed or failed conversation and any side chats it owns.
func (s *Service) Delete(ctx context.Context, id, user string) error {
	_, err := s.DeleteChats(ctx, id, user)
	return err
}

// DeleteChats takes the full membership from storage, independent of the
// history cap in the sidebar. Closing a chat alone never cascades.
func (s *Service) DeleteChats(ctx context.Context, id, user string) ([]string, error) {
	row, err := s.Records.Require(id, user)
	if err != nil {
		return nil, err
	}
	if row.Status == sessionstate.Closing {
		return nil, sessionClosing()
	}
	if row.Status != sessionstate.Closed && row.Status != sessionstate.Error {
		return nil, conversationErr(http.StatusConflict, conversationcodes.SessionCloseRequired, "close the session before deleting it")
	}
	if err := s.waitSessionsIdle(ctx, []string{id}); err != nil {
		return nil, err
	}
	rows, err := s.DeletionGroup(ctx, row)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	if len(rows) > 1 {
		if err := s.stopSideChats(ctx, rows[1:], ids[1:]); err != nil {
			return nil, err
		}
	}
	if err := s.deleteChatGroup(ctx, rows); err != nil {
		return nil, err
	}
	for _, key := range ids {
		s.runtime.Forget(key)
	}
	s.collectRetiredPreviews()
	s.collectAttachments()
	return ids, nil
}

// Release workers outside SQL locks. A release failure leaves every history
// intact, so a retry can finish pending closes and delete the complete group.
func (s *Service) stopSideChats(ctx context.Context, rows []conversationapi.Session, ids []string) error {
	for i := range rows {
		row := &rows[i]
		if row.Status == sessionstate.Closed || row.Status == sessionstate.Error {
			continue
		}
		if err := s.closeSession(ctx, row); err != nil {
			return err
		}
		closed, err := s.LoadContext(ctx, row.ID)
		if err != nil {
			return err
		}
		if closed.Status != sessionstate.Closed || closed.ChatID != row.ChatID {
			return conversationErr(http.StatusConflict, apperr.RequestConflict, "side chat restarted during deletion")
		}
		*row = *closed
	}
	return s.waitSessionsIdle(ctx, ids)
}

// A cancelled turn may still be committing its final message locally or on
// a peer. Bound the drain outside SQL locks for both the target and its sides.
func (s *Service) waitSessionsIdle(ctx context.Context, ids []string) error {
	timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for delay := 25 * time.Millisecond; ; delay = min(delay*2, 400*time.Millisecond) {
		err := s.checkSessionsIdle(timeout, ids)
		if !apperr.IsCode(err, conversationcodes.QueueRecovering) && !apperr.IsCode(err, conversationcodes.SessionReplyPending) {
			return err
		}
		select {
		case <-timeout.Done():
			return err
		case <-time.After(delay):
		}
	}
}

func (s *conversationRows) deleteChatGroup(ctx context.Context, rows []conversationapi.Session) error {
	return database.NewHandle(s.db).For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(ctx, tx)
		current, err := s.DeletionGroup(ctx, &rows[0])
		if err != nil {
			return err
		}
		if !slices.EqualFunc(current, rows, func(a, b conversationapi.Session) bool {
			return a.ID == b.ID && a.ChatVersion == b.ChatVersion && a.Status == b.Status
		}) {
			return conversationErr(http.StatusConflict, apperr.RequestConflict, "chat group changed during deletion")
		}
		if len(rows) == 1 {
			return s.deleteSessionRows(ctx, &rows[0])
		}
		return s.RetireWorkspaceRows(ctx, rows, true, deleteSessionChanges, func(tx *gorm.DB) error {
			if rows[0].WorkspaceDeleted {
				return s.retireSpaces(tx, []string{rows[0].SpaceID})
			}
			return nil
		})
	})
}
