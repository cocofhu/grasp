package engine

import (
	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// nodeLanguageOf reads the frozen node language for a clarification command.
func (e *Engine) nodeLanguageOf(runID, nodeID string) lang.Tag {
	var run models.Run
	if err := e.db.Select("id", "graph").First(&run, "id = ?", runID).Error; err != nil {
		return lang.Default
	}
	return run.Graph.NodeLanguage(nodeID)
}

func (e *Engine) recordTerminalAudit(runID string, status models.RunStatus) {
	action := models.AuditActionRunCompleted
	switch status {
	case models.RunStatusFailed:
		action = models.AuditActionRunFailed
	case models.RunStatusCancelled:
		action = models.AuditActionRunCancelled
	} //exhaustive:ignore Only failures and cancellations replace the completion audit action.
	e.recordAudit(auditapi.Record{
		Actor:        audit.SystemActor(),
		CallerKind:   string(models.CallerKindSystem),
		Action:       action,
		ResourceType: "run",
		ResourceID:   runID,
		RunID:        runID,
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "run " + string(status),
		Payload:      map[string]any{"status": status, "trigger": "engine", "runId": runID},
	})
}

func (e *Engine) writeRunErrorArtifact(runID string, degrade prompts.Key) {
	if e.store == nil {
		return
	}
	info := e.runFailures().AggregateRunFailure(runID, degrade)
	body, err := runmodule.MarshalRunErrorJSON(info)
	if err != nil {
		log.Warn().Str("run_id", runID).Err(err).Msg("marshal run_error.json failed")
		return
	}
	nodeID := info.FailedNode
	if _, err := e.store.Save(runID, nodeID, runmodule.RunErrorArtifactName, "json", body); err != nil {
		log.Warn().Str("run_id", runID).Err(err).Msg("save run_error.json failed")
	}
}

// logDB records a GORM write error on an engine best-effort persistence path.
// The FSM keeps driving the run from its in-memory context, but a silent DB
// write failure previously desynced the persisted run / UI from reality with no
// trace at all; this surfaces it in the logs so it can be diagnosed. Control
// flow is intentionally unchanged — these writes are recovery-friendly (a
// resume reloads from the DB) and aborting mid-transition would be worse.
func logDB(res *gorm.DB, runID, op string) {
	if res != nil {
		logDBError(res.Error, runID, op)
	}
}

func logDBError(err error, runID, op string) {
	if err != nil {
		log.Error().Str("run_id", runID).Str("op", op).Err(err).Msg("engine db write failed")
	}
}
