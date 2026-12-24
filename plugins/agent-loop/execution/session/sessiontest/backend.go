package sessiontest

import (
	"context"
	"encoding/json"
	"time"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Chatter interface {
	ChatWithTimeout(context.Context, uint, string, []blob.PromptImage, time.Duration, *messageapi.ChatExecution, func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error)
	Cancel(uint)
}

type Backend struct{ Chat Chatter }

func (Backend) CanResume() bool { return false }
func (Backend) Bind(context.Context, *conversationapi.Session, *messageapi.ChatExecution) error {
	return nil
}
func (b Backend) Cancel(_ string, id uint) {
	if id != 0 {
		b.Chat.Cancel(id)
	}
}
func (b Backend) Run(ctx context.Context, id uint, _ *conversationapi.Session, prompt string, images []blob.PromptImage, execution *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	return b.Chat.ChatWithTimeout(ctx, id, prompt, images, 0, execution, onEvent)
}
func (b Backend) Steer(ctx context.Context, _ string, id uint, text string, images []blob.PromptImage, claim func() bool) turnqueue.SteerResult {
	st, ok := b.Chat.(interface {
		Steer(context.Context, uint, string, []blob.PromptImage) (gateway.SteerStatus, error)
	})
	if !ok {
		return turnqueue.SteerRejected
	}
	if claim != nil && !claim() {
		return turnqueue.SteerDeferred
	}
	status, err := st.Steer(ctx, id, text, images)
	if err != nil && ctx.Err() != nil {
		return turnqueue.SteerUnconfirmed
	}
	return runtime.SteerResult(status, err)
}
