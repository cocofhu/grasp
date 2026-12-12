package main

import (
	"strings"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/run"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func (w *workflowArtifactWriter) bindFileDelivery(delivery *artifact.LegacyDelivery, solo *solosession.SoloService, runs *run.Service) {
	delivery.FileScope = w.fileScope
	delivery.CurrentTurn = func(runID, nodeID string) (artifact.Turn, error) {
		if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
			return solo.CurrentArtifactTurn(runID, nodeID)
		}
		turn, err := w.fileTurn(runID, nodeID, solo.CurrentArtifactTurn)
		if err != nil {
			return artifact.Turn{}, err
		}
		visit, ok := runs.StateRun(runID, nodeID)
		if !ok || visit.ID != turn.StateRunID {
			return artifact.Turn{}, prompts.NewError(prompts.StatusTurnStopped, nil)
		}
		turn.Iteration = visit.Iteration
		return turn, nil
	}
	delivery.Published = solo.ArtifactDelivered
}
