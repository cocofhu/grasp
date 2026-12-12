// Package sandboxrecovery reads the saved run inputs used to recover a sandbox.
package sandboxrecovery

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

func (r *Reader) WorkflowMCPToken(ctx context.Context, runID string) (string, error) {
	var run models.Run
	if err := database.NewHandle(r.db).For(ctx).Select("mcp_token").Take(&run, "id = ?", runID).Error; err != nil {
		return "", err
	}
	if run.McpToken == "" {
		return "", errors.New("workflow run has no MCP binding")
	}
	return run.McpToken, nil
}

func (r *Reader) WorkflowEnvironment(ctx context.Context, runID string) ([]models.EnvEntry, error) {
	var run models.Run
	err := database.NewHandle(r.db).For(ctx).Select("sandbox_env").
		Take(&run, "id = ? AND execution_version = ?", runID, models.RunExecutionSession).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return run.SandboxEnv, err
}

type Reader struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Reader {
	return &Reader{db: db}
}

// Cancelled reports whether the saved Run authorizes cancellation cleanup.
func (r *Reader) Cancelled(runID string) bool {
	var run models.Run
	return r.db.Select("status").First(&run, "id = ?", runID).Error == nil && run.Status == models.RunStatusCancelled
}
