package services

import (
	"context"
	"errors"
	"io"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func NewArtifactDeliveryService(db *gorm.DB, arts *ArtifactService, preview *PreviewService) *ArtifactDeliveryService {
	return NewFileDeliveryService(db, arts, func(ctx context.Context, runID, nodeID, path string) (io.ReadCloser, string, error) {
		if preview == nil || preview.mgr == nil {
			return nil, "", errors.New("sandbox file export is unavailable")
		}
		row, ok := preview.PreviewSandbox(runID, nodeID)
		if !ok || row.Status != models.SandboxStatusRunning {
			return nil, "", errors.New("authorized sandbox is not active")
		}
		sb, err := preview.mgr.AttachNoEnsure(ctx, row.Name)
		if err != nil {
			return nil, "", err
		}
		r, err := sb.OpenArtifactFile(ctx, path)
		session := ""
		if row.Purpose == models.SandboxPurposeSolo {
			session = row.ThreadID
		}
		return r, session, err
	})
}
