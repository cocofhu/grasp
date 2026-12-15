package soloflow

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// ErrWorkflowEnded stops a worker whose run was cancelled during preparation.
var ErrWorkflowEnded = errors.New("workflow run no longer accepts turns")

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
	UsedPreamble bool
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
	Status    models.SoloMessageStatus
	ErrorText string
	Err       error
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
	SaveResult        func(string, time.Time, P, TurnInput, TurnOutput) error
}

// ExecuteTurn runs the original sequence on the worker context.
func ExecuteTurn[P any](ctx context.Context, q *Turn, steps ExecutionSteps[P]) (bool, error) {
	started := time.Now()
	if q.Command.ChangesContext() {
		err := steps.ContextCommand(ctx, q, started)
		if err != nil {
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
	if err != nil {
		steps.PreparationFailed(ctx, user, started, err)
		return stopped, err
	}
	in := steps.BuildInput(q, user.References, prep)
	finishChanges := steps.BeginChanges(ctx, prep, q.ID)
	if q.Command.Name == "" {
		ctx = sandboxgw.WithSoloChat(ctx)
	}
	out := steps.RunAgent(ctx, prep, in)
	finishChanges(out.Err != nil || ctx.Err() != nil)
	if saveErr := steps.SaveResult(q.ID, started, prep, in, out); saveErr != nil {
		return ctx.Err() != nil || errors.Is(out.Err, ErrWorkflowEnded), saveErr
	}
	if out.Err != nil {
		return ctx.Err() != nil || errors.Is(out.Err, ErrWorkflowEnded), out.Err
	}
	return false, nil
}

// AgentSteps access the active resident, tool asks, and its streamed reply.
type AgentSteps struct {
	AskRunID    func(uint) string
	TakeAsks    func(string) ([]models.ReactQuestion, []models.ReactForm)
	Chat        func(context.Context, uint, string, []models.PromptImage) (*models.TokenUsage, models.TokenUsageByModel, error)
	DrainReply  func() (string, []json.RawMessage)
	Language    func() lang.Tag
	FailureText func(error) string
}

// RunAgent sends a prepared prompt and collects the reply and tool asks.
func RunAgent(ctx context.Context, sandboxID uint, in TurnInput, steps AgentSteps) TurnOutput {
	out := TurnOutput{Err: in.Err}
	askRunID := steps.AskRunID(sandboxID)
	steps.TakeAsks(askRunID)
	if out.Err == nil {
		out.Usage, out.ByModel, out.Err = steps.Chat(ctx, sandboxID, in.Prompt, in.Images)
	}
	out.Questions, out.Forms = steps.TakeAsks(askRunID)
	out.Text, out.Events = steps.DrainReply()

	out.Status = models.SoloMessageStatusOK
	switch {
	case ctx.Err() != nil || errors.Is(out.Err, ErrWorkflowEnded):
		// An interrupted turn keeps its partial output.
		out.Status, out.ErrorText = models.SoloMessageStatusStopped, prompts.Text(steps.Language(), prompts.StatusTurnStopped, nil)
	case out.Err != nil:
		out.Status, out.ErrorText = models.SoloMessageStatusFailed, steps.FailureText(out.Err)
	}
	return out
}
