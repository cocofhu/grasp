package conversationops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// SavedTurn identifies the user row saved before preparing the resident.
type SavedTurn struct {
	ID         string
	ContextID  string
	References []chatref.Reference
}

// TurnInput is the prompt for the Agent, or the error building that prompt.
type TurnInput struct {
	Prompt       string
	Images       []blob.PromptImage
	ResetContext bool
	Err          error
}

// TurnOutput is the Agent reply and its terminal result.
type TurnOutput struct {
	Text      string
	Events    []json.RawMessage
	Usage     *tokens.TokenUsage
	ByModel   tokens.TokenUsageByModel
	Status    message.ConversationMessageStatus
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
	BuildInput        func(*Turn, []chatref.Reference, P) TurnInput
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
		if err != nil && !errors.Is(err, turnqueue.ErrQueueReplaced) && !errors.Is(context.Cause(ctx), message.ErrExecutionLost) {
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
	if errors.Is(context.Cause(ctx), message.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if err != nil {
		steps.PreparationFailed(ctx, user, started, err)
		return stopped, err
	}
	in := steps.BuildInput(q, user.References, prep)
	finishChanges := steps.BeginChanges(ctx, prep, q.ID)
	out := steps.RunAgent(ctx, prep, in)
	if errors.Is(context.Cause(ctx), message.ErrExecutionLost) {
		return false, turnqueue.ErrQueueReplaced
	}
	if out.NeedsResume {
		// Recovery owns the only terminal write. Keep the workspace capture
		// open while the original operation can still change files.
		observer := q.Dispatched()
		return steps.ResumeDispatched(ctx, &observer, started)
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
	Chat        func(context.Context, uint, string, []blob.PromptImage) (*tokens.TokenUsage, tokens.TokenUsageByModel, error)
	DrainReply  func() (string, []json.RawMessage)
	FailureText func(error) string
}

// RunAgent sends a prepared prompt or observes its streamed reply.
func RunAgent(ctx context.Context, sandboxID uint, in TurnInput, steps AgentSteps) TurnOutput {
	out := TurnOutput{Err: in.Err}
	if out.Err == nil {
		out.Usage, out.ByModel, out.Err = steps.Chat(ctx, sandboxID, in.Prompt, in.Images)
	}
	out.Text, out.Events = steps.DrainReply()

	out.Status = message.ConversationMessageStatusOK
	switch {
	case ctx.Err() != nil:
		// An interrupted turn keeps its partial output.
		out.Status, out.ErrorText = message.ConversationMessageStatusStopped, prompts.Text(lang.EN, agentloopmsg.StatusTurnStopped, nil)
	case out.Err != nil:
		out.Status, out.ErrorText = message.ConversationMessageStatusFailed, steps.FailureText(out.Err)
	}
	return out
}
