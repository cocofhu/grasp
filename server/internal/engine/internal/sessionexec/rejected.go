package sessionexec

import (
	"context"
	"errors"
	"slices"
	"strings"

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
	turn.Input, turn.Annotations, turn.Confirmation = nil, nil, ""
	turn.Instruction, turn.InstructionImages = "", nil
}

// Older outboxes stored the confirmation in Instruction, even when a
// preceding message still held the only copy of the task.
func splitLegacyConfirmation(turn *models.RunSessionTurn, node *models.Node) {
	if turn.Kind != models.RunSessionTurnConfirm || turn.Confirmation != "" {
		return
	}
	suffix := prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowConfirm, nil)
	if turn.Instruction == suffix {
		turn.Instruction, turn.Confirmation = "", suffix
	} else if task, ok := strings.CutSuffix(turn.Instruction, "\n\n"+suffix); ok {
		turn.Instruction, turn.Confirmation = task, suffix
	}
}

func retainTask(turn *models.RunSessionTurn, node *models.Node) {
	splitLegacyConfirmation(turn, node)
	turn.Input, turn.Annotations, turn.Confirmation = nil, nil, ""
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
		if turn.Kind == models.RunSessionTurnAutomatic {
			clearInput(turn)
			advance(r, v, node, "", v.Error, false)
		} else {
			if turn.Kind == models.RunSessionTurnOpening && !turn.GeneratedOpening {
				r.FirstMessage = nil
			}
			retainTask(turn, node)
			passUndeliveredInstruction(flow.Turns, node)
		}
		return true, nil
	})
}

func hasInstruction(turn models.RunSessionTurn) bool {
	return turn.Instruction != "" || len(turn.InstructionImages) > 0
}

// A settled dialogue turn keeps its private task only when the provider
// confirms non-delivery. Move it once, without copying visible user content.
func passUndeliveredInstruction(turns []models.RunSessionTurn, node *models.Node) {
	var source *models.RunSessionTurn
	for i := range turns {
		turn := &turns[i]
		if turn.Settled && hasInstruction(*turn) {
			source = turn
			continue
		}
		if source == nil || turn.Settled || turn.TurnID != "" {
			continue
		}
		// A queued confirmation may hold only the permission to finish,
		// while an automatic retry already carries the original request.
		splitLegacyConfirmation(turn, node)
		if !hasInstruction(*turn) {
			turn.Instruction, turn.InstructionImages = source.Instruction, source.InstructionImages
		}
		clearInput(source)
		return
	}
}
