package conversationops

import "context"

// A stale discovery can race retirement. Drop that recovery request on a
// confirmed hold. On a read failure keep the request deferred for retry.
func (r *Runtime[C]) reviewBlocksRecovery(id string) bool {
	review, err := r.pending.ActionReview(context.Background(), id)
	if review != nil {
		r.finishRecovery(id)
	}
	return err != nil || review != nil
}

// ResumeReviewedQueue only schedules the addressed FIFO. The normal
// snapshot and claim checks serialize a concurrent recovery on another node.
func (r *Runtime[C]) ResumeReviewedQueue(id string) {
	_, unlock := r.lockSession(id)
	r.restoreMu.Lock()
	r.deferredRestores[id] = true
	r.restoreMu.Unlock()
	unlock()
	rows, err := r.pending.ReadQueue(context.Background(), id, true)
	if err == nil {
		r.restoreSession(id, rows)
	}
}
