package conversationops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// SavedTurn identifies the user row saved before preparing the resident.
type SavedTurn struct {
	ID         string
	ContextID  string
	References []models.MessageReference
}

// TurnInput is the prompt for the Agent, or the error building that prompt.
type TurnInput struct {
	Prompt       string
	Images       []models.PromptImage
	ResetContext bool
	Err          error
}

// TurnOutput is the Agent reply and its terminal result.
type TurnOutput struct {
	Text      string
	Events    []json.RawMessage
	Usage     *models.TokenUsage
	ByModel   models.TokenUsageByModel
	Questions []models.ReactQuestion
	Forms     []models.ReactForm
	Status    models.ConversationMessageStatus
	ErrorText string
	Err       error
	// NeedsResume means the prompt was sent but the terminal reply is unknown.
	NeedsResume bool
}

// ExecutionSteps keep a single prepared turn with its existing record owner.
type ExecutionSteps[P any] struct {
	ContextCommand    func(context.Context, *Turn, time.Time) error
	SaveUser          func(*Turn, time.Time) (SavedTurn, error)
	PreparationFailed func(context.Context, SavedTurn, time.Time, error)
	Prepare           func(context.Context, string, time.Time) (P, bool, error)
	BuildInput        func(*Turn, []models.MessageReference, P) TurnInput
	BeginChanges      func(context.Context, P, string) func(bool)
	RunAgent          func(context.Context, P, TurnInput) TurnOutput
	ResumeDispatched  func(context.Context, *Turn, time.Time) (bool, error)
	SaveResult        func(string, time.Time, P, TurnInput, TurnOutput) error
}

// ExecuteTurn runs the original sequence on the worker context.
func ExecuteTurn[P any](ctx context.Context, q *Turn, steps ExecutionSteps[P]) (bool, error) {
	started := time.Now()
	if q.Command.ChangesContext() {
		err := steps.ContextCommand(ctx, q, started)
		if err != nil && !errors.Is(err, turnqueue.ErrQueueReplaced) && !errors.Is(context.Cause(ctx), models.ErrExecutionLost) {
			if user, saveErr := steps.SaveUser(q, started); saveErr == nil {
				steps.PreparationFailed(ctx, user, started, err)
			}
		}
		return ctx.Err() != nil, err
	}
	user, err := steps.SaveUser(q, started)
	if err != nil {
		return false, err
	}
	prep, stopped, err := steps.Prepare(ctx, q.ID, started)
	if errors.Is(context.Cause(ctx), models.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if err != nil {
		steps.PreparationFailed(ctx, user, started, err)
		return stopped, err
	}
	in := steps.BuildInput(q, user.References, prep)
	finishChanges := steps.BeginChanges(ctx, prep, q.ID)
	out := steps.RunAgent(ctx, prep, in)
	if errors.Is(context.Cause(ctx), models.ErrExecutionLost) {
		finishChanges(true)
		return false, turnqueue.ErrQueueReplaced
	}
	if out.NeedsResume {
		// Recovery owns the only terminal write. Keep the workspace capture
		// open while the original operation can still change files.
		observer := q.Dispatched()
		observer.PendingQuestions, observer.PendingForms = out.Questions, out.Forms
		stopped, err := steps.ResumeDispatched(ctx, &observer, started)
		finishChanges(stopped || err != nil)
		return stopped, err
	}
	finishChanges(out.Err != nil || ctx.Err() != nil)
	if saveErr := steps.SaveResult(q.ID, started, prep, in, out); saveErr != nil {
		return ctx.Err() != nil, saveErr
	}
	if out.Err != nil {
		return ctx.Err() != nil, out.Err
	}
	return false, nil
}

// AgentSteps access the active resident and its streamed reply.
type AgentSteps struct {
	Chat        func(context.Context, uint, string, []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error)
	DrainReply  func() (string, []json.RawMessage)
	Language    func() lang.Tag
	FailureText func(error) string
}

// RunAgent sends a prepared prompt or observes its streamed reply.
func RunAgent(ctx context.Context, sandboxID uint, in TurnInput, steps AgentSteps) TurnOutput {
	out := TurnOutput{Err: in.Err}
	if out.Err == nil {
		out.Usage, out.ByModel, out.Err = steps.Chat(ctx, sandboxID, in.Prompt, in.Images)
	}
	out.Text, out.Events = steps.DrainReply()

	out.Status = models.ConversationMessageStatusOK
	switch {
	case ctx.Err() != nil:
		// An interrupted turn keeps its partial output.
		out.Status, out.ErrorText = models.ConversationMessageStatusStopped, prompts.Text(steps.Language(), prompts.StatusTurnStopped, nil)
	case out.Err != nil:
		out.Status, out.ErrorText = models.ConversationMessageStatusFailed, steps.FailureText(out.Err)
	}
	return out
}
