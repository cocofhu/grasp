package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) MarkModelHandoff(ctx context.Context, threadID string, sandboxID uint) error {
	return s.db.For(ctx).Model(&models.SoloSession{}).Where("id = ? AND sandbox_id = ?", threadID, sandboxID).
		Update("model_context_pending", true).Error
}
