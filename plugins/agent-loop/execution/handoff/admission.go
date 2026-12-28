package handoff

import (
	"context"
	"time"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// Task ties one handoff prompt to the source that authorized its delivery.
type Task struct {
	source    *conversationapi.Session
	artifacts []attachments.FileRef
	recheck   func(context.Context) error
	turn      conversationops.Turn
}

// Publish rechecks the source grants and commits the session, first turn and
// user message under the same workspace lock as a normal session creation.
func (s Executor) Publish(ctx context.Context, loc projectapi.Location, key string, row *conversationapi.Session, first *Task, queue firstTurnQueue, publish publication) error {
	// Checkout may be slow. Recheck grants after preparation, then fence
	// lifecycle changes in the same transaction that admits the first turn.
	if err := first.recheck(ctx); err != nil {
		return err
	}
	first.turn.HandoffContextID = new(row.ContextID)
	return queue.AdmitFirst(row.ID, &first.turn, func(save func(context.Context) error) error {
		err := publish(ctx, row.UserID, loc, func(txCtx context.Context) error {
			if err := s.Records.LockWorkspaceAdmission(txCtx, row.SandboxID); err != nil {
				return err
			}
			if err := s.Records.LockHandoffSource(txCtx, first.source); err != nil {
				return err
			}
			if err := turnqueue.CheckPlatformCall(txCtx, first.source.ID, ""); err != nil {
				return err
			}
			if err := s.Records.CreateSessionWithKey(txCtx, key, row); err != nil {
				return err
			}
			if len(first.artifacts) > 0 {
				if err := s.Share(txCtx, first.source.ID, first.source.ChatID, row.ID, first.artifacts); err != nil {
					return err
				}
			}
			if err := save(txCtx); err != nil {
				return err
			}
			return s.Records.SaveHandoffMessage(txCtx, row, first.turn.ID, first.turn.Text)
		})
		if err != nil {
			// COMMIT may have succeeded without an acknowledgment. The
			// random session ID distinguishes our commit from a concurrent one.
			check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if id, lookupErr := s.Records.CreationSessionID(check, key, row.CreateDigest); lookupErr == nil && id == row.ID {
				return nil
			}
		}
		return err
	})
}
