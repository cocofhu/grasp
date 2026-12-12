package store

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
)

func (s *Records) SaveSoloRoute(ctx context.Context, sandboxID uint, modelFingerprint, host string, port int) error {
	return s.db.For(ctx).Model(&models.Sandbox{}).Where("id = ?", sandboxID).
		Updates(map[string]any{"model_binding_fingerprint": modelFingerprint, "host": host, "acp_port": port}).Error
}

func (s *Records) SaveSoloAgentRoute(ctx context.Context, id uint, change api.SoloAgentRoute) error {
	result := s.db.For(ctx).Model(&models.Sandbox{}).
		Where("id = ? AND profile = ? AND purpose = ? AND status = ?", id, change.From, models.SandboxPurposeSolo, models.SandboxStatusRunning).
		Updates(map[string]any{
			"profile": change.To, "model_binding_fingerprint": change.ModelFingerprint,
			"git_bindings_fingerprint": change.GitFingerprint, "host": change.Host, "acp_port": change.Port,
		})
	if result.Error == nil && result.RowsAffected != 1 {
		return errors.New("resident no longer matches the previous Agent")
	}
	return result.Error
}
