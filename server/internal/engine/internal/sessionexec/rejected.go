package sessionexec

import (
	"context"
	"errors"
	"slices"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Only deterministic validation errors can retire a request without a receipt.
// A disconnect may have lost the acknowledgement of a successful submission.
func invalidInput(err error) bool {
	var coded *apperr.Error
	if !errors.As(err, &coded) {
		return false
	}
	return slices.Contains([]apperr.Code{
		apperr.SkillRequired, apperr.SkillNotFound, apperr.CommandHasAttachments,
		apperr.CommandContextShared, apperr.ContentRequired,
	}, coded.Code)
}

func clearInput(turn *models.RunSessionTurn) {
	turn.Input, turn.Annotations, turn.Instruction, turn.InstructionImages = nil, nil, "", nil
}

// rejectInput also handles commands saved before validation, or a skill
// removed after admission. Keep the id for deduplication, never the payload.
func (e Engine) rejectInput(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, queued models.RunSessionTurn) error {
	return e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		flow := r.SessionFlow
		turn := findTurn(flow, queued.RequestID)
		if turn == nil || turn.Settled || turn.TurnID != "" {
			return false, nil
		}
		turn.Settled = true
		turn.Failure = prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowInvalidInput, nil)
		v.Error = turn.Failure
		clearInput(turn)
		if turn.Kind == models.RunSessionTurnAutomatic {
			advance(r, v, node, "", v.Error, false)
		} else {
			if turn.Kind == models.RunSessionTurnOpening {
				r.FirstMessage = nil
			}
			transferInstruction(flow.Turns, node, queued)
		}
		return true, nil
	})
}

func transferInstruction(turns []models.RunSessionTurn, node *models.Node, rejected models.RunSessionTurn) {
	if rejected.Instruction == "" || rejected.Kind == models.RunSessionTurnConfirm {
		return
	}
	for i := range turns {
		next := &turns[i]
		if next.Settled || next.TurnID != "" {
			continue
		}
		next.Instruction, next.InstructionImages = rejected.Instruction, rejected.InstructionImages
		if next.Kind == models.RunSessionTurnConfirm {
			next.Instruction = confirmInstruction(node, next.Instruction)
		}
		return
	}
}
