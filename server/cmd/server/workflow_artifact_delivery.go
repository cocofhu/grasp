package main

import (
	"strings"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/run"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func (w *workflowArtifactWriter) bindFileDelivery(delivery *artifact.LegacyDelivery, solo *solosession.SoloService, eng *engine.Engine, runs *run.Service, previews *preview.Service) {
	delivery.FileScope = w.fileScope
	delivery.CurrentTurn = func(runID, nodeID string) (artifact.Turn, error) {
		if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
			return solo.CurrentArtifactTurn(runID, nodeID)
		}
		if turn, scoped, err := w.fileTurn(runID, nodeID, solo.CurrentArtifactTurn); scoped {
			if visit, ok := runs.StateRun(runID, nodeID); err == nil && ok && visit.ID == turn.StateRunID {
				turn.Iteration = visit.Iteration
			}
			return turn, err
		}
		turn, err := eng.CurrentArtifactTurn(runID, nodeID)
		if row, ok := previews.PreviewSandbox(runID, nodeID); ok {
			turn.SandboxID = row.ID
		}
		return turn, err
	}
	delivery.Published = func(runID, nodeID string, turn artifact.Turn, file models.ArtifactAttachment) {
		if turn.SessionID != "" {
			solo.ArtifactDelivered(runID, nodeID, turn, file)
		} else {
			eng.ArtifactDelivered(runID, nodeID, turn, file)
		}
	}
}
