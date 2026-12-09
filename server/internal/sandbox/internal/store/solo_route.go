package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

func (s *Records) SaveSoloRoute(ctx context.Context, sandboxID uint, modelFingerprint, host string, port int) error {
	return s.db.For(ctx).Model(&models.Sandbox{}).Where("id = ?", sandboxID).
		Updates(map[string]any{"model_binding_fingerprint": modelFingerprint, "host": host, "acp_port": port}).Error
}
