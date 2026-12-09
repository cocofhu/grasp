package sandboxops

import (
	"context"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/run"
	runapi "github.com/cocofhu/grasp/internal/run/api"
	"github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"gorm.io/gorm"
)

type ArtifactFileSave struct {
	db        database.Handle
	runs      runapi.ArtifactFileOwner
	sandboxes sandboxapi.ArtifactFileOwner
}

func NewArtifactFileSave(db *gorm.DB) *ArtifactFileSave {
	return &ArtifactFileSave{
		db:        database.NewHandle(db),
		runs:      run.NewArtifactFileOwner(db),
		sandboxes: sandbox.NewArtifactFileOwner(db),
	}
}

// SaveFileRevision locks the persistent owner before looking up a named file.
func (s *ArtifactFileSave) SaveFileRevision(ctx context.Context, runID string, write artifactapi.FileRevisionWriter) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		found, err := s.runs.LockFileNamespace(txCtx, runID)
		if err != nil {
			return err
		}
		if !found {
			if err := s.sandboxes.LockFileNamespace(txCtx, runID); err != nil {
				return err
			}
		}
		return write.WriteFileRevision(txCtx, s.runs.ReadFileWorkflow)
	})
}
