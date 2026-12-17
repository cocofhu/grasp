package sessionexec

import (
	"testing"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
)

func TestDecideResult(t *testing.T) {
	confirm, automatic := models.RunSessionTurnConfirm, models.RunSessionTurnAutomatic
	done := api.TurnResult{Status: string(models.WorkflowTurnSucceeded)}
	interrupted := api.TurnResult{Status: string(models.WorkflowTurnStopped)}
	withdrawn := api.TurnResult{Status: string(models.WorkflowTurnStopped), UserStopped: true, NotDispatched: true}
	stopped := api.TurnResult{Status: string(models.WorkflowTurnStopped), UserStopped: true}
	local := api.TurnResult{Status: string(models.WorkflowTurnSucceeded), NotDispatched: true}
	pass := judgement{finished: true}
	failed := judgement{verdict: true, missing: []string{"report"}}
	missing := judgement{finished: true, missing: []string{"report"}}
	for _, tc := range []struct {
		name            string
		kind            models.RunSessionTurnKind
		receipt         api.TurnResult
		judged          judgement
		retries, nudges int
		want            turnAction
	}{
		{"reply cannot complete", models.RunSessionTurnReply, done, pass, 1, 1, keepVisit},
		{"opening cannot retry", models.RunSessionTurnOpening, interrupted, judgement{}, 1, 1, keepVisit},
		{"failure vetoes nudge", automatic, done, failed, 1, 1, rejectVerdict},
		{"failure vetoes transport retry", automatic, interrupted, failed, 1, 1, rejectVerdict},
		{"completion before user stop", confirm, stopped, pass, 1, 1, acceptVerdict},
		{"withdrawn before dispatch", confirm, withdrawn, judgement{}, 1, 1, keepVisit},
		{"withdrawn automatic", automatic, withdrawn, judgement{}, 1, 1, stopAutomatic},
		{"stop with missing product", confirm, stopped, missing, 1, 1, keepVisit},
		{"local context command", confirm, local, judgement{}, 1, 1, keepVisit},
		{"restart permits retry", confirm, interrupted, judgement{}, 1, 1, retryDelivery},
		{"transport failure cannot nudge", automatic, interrupted, judgement{}, 0, 1, failVisit},
		{"missing product cannot retry", confirm, done, missing, 1, 0, rejectConfirmation},
		{"nudge incomplete delivery", automatic, done, missing, 0, 1, requestProducts},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decideResult(tc.kind, &tc.receipt, tc.judged, tc.retries, tc.nudges); got != tc.want {
				t.Fatalf("got action %d, want %d", got, tc.want)
			}
		})
	}
}
