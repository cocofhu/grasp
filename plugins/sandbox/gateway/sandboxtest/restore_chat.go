package sandboxtest

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// RestoreChat blocks every turn until Release closes and records prompts.
type RestoreChat struct {
	mu      sync.Mutex
	prompts []string
	Started chan string
	Release chan struct{}
}

func NewRestoreChat(blocking bool) *RestoreChat {
	c := &RestoreChat{Started: make(chan string, 16), Release: make(chan struct{})}
	if !blocking {
		close(c.Release)
	}
	return c
}

func (c *RestoreChat) ChatWithTimeout(ctx context.Context, _ uint, text string, _ []blob.PromptImage, _ time.Duration, _ *message.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.mu.Lock()
	c.prompts = append(c.prompts, text)
	c.mu.Unlock()
	c.Started <- text
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-c.Release:
	}
	event, _ := json.Marshal(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "reply to " + text}})
	onEvent(event)
	return nil, nil, nil
}

func (*RestoreChat) Cancel(uint) {}

func (c *RestoreChat) Seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prompts...)
}
