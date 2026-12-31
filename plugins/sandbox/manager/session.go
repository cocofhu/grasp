package sandboxops

import (
	"context"
	"encoding/json"
	"errors"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

// ErrChatSelectionChanged permits resolving the route again before any
// provider work has started. Session and permission changes never use it.
var ErrChatSelectionChanged = errors.New("agent session model selection no longer current")

// ProjectRuntime separates compute ownership from a chat's native execution.
// A caller must resolve the project and authorize the conversation first.
type ProjectRuntime interface {
	ProjectSandbox(ctx context.Context, projectOwner, projectID string, repos []reporef.SessionRepo) (*sandboxrecord.Resident, error)
	BindChat(context.Context, conversationapi.ChatBinding, agentapi.Agent, string) (map[string]string, error)
	CloseChat(context.Context, conversationapi.ChatBinding) error
	SessionClient(sessionID string) *gateway.ACPClient
	ObservingTurn(sessionID, turnID string) bool
	// ConfirmTurn delivers an already committed assistant receipt to the original worker.
	ConfirmTurn(context.Context, conversationapi.ChatBinding, agentapi.Agent, string, int) error
	// ResumeTurn returns the original operation's report to the observing worker.
	ResumeTurn(context.Context, conversationapi.ChatBinding, agentapi.Agent, string, *message.ChatExecution, func(json.RawMessage)) (*usageinput.Report, error)
	RunChat(context.Context, conversationapi.ChatBinding, string, []blob.PromptImage, *message.ChatExecution, func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error)
}

type chatWake struct{ sessionID, chatID string }

// WithChatWake identifies an already authorized conversation for a readiness
// probe. Background project recovery and manual wakes have no such hint.
func WithChatWake(ctx context.Context, sessionID, chatID string) context.Context {
	return context.WithValue(ctx, chatWake{}, chatWake{sessionID, chatID})
}

func ChatWakeTarget(ctx context.Context) (sessionID, chatID string) {
	target, _ := ctx.Value(chatWake{}).(chatWake)
	return target.sessionID, target.chatID
}
