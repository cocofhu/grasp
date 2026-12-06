package engine

import "github.com/cocofhu/grasp/internal/models"

func (e *Engine) getOrCreateReviewSession(runID, producerID string, kind models.ConversationKind) *reviewSession {
	return e.reviewSess.GetOrCreate(e.laneSessionKey(runID, producerID, ""), func() *reviewSession {
		return e.newReviewSession(runID, producerID, "", "", kind)
	})
}
