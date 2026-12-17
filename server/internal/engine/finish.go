package engine

import (
	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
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
