package run

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/internal/store"
)

func NewSessionExecution(db *gorm.DB) *store.SessionExecution {
	return store.NewSessionExecution(db)
}

// DispatchableRuns selects the runs that may deliver to this session. The
// receipt store checks this predicate in each conditional worker transition.
// Startup temporarily requeues running workflows before resuming them.
func DispatchableRuns(ctx context.Context, db database.Handle, sessionID string) *gorm.DB {
	q := db.For(ctx).Model(&models.Run{}).Select("id").
		Where("execution_version = ? AND session_id = ? AND status IN ?", models.RunExecutionSession, sessionID, []models.RunStatus{models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman})
	switch q.Dialector.Name() {
	case gormDialectPostgres:
		return q.Where("COALESCE(CAST(session_flow AS jsonb)->>'closeQueued', 'false') = 'false'")
	case gormDialectMysql:
		return q.Where("COALESCE(JSON_UNQUOTE(JSON_EXTRACT(session_flow, '$.closeQueued')), 'false') = 'false'")
	default:
		return q.Where("COALESCE(json_extract(session_flow, '$.closeQueued'), 0) = 0")
	}
}
