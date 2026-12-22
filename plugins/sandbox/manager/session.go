package sandboxops

import (
	"context"
	"encoding/json"
	"errors"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

// ErrChatSelectionChanged permits resolving the route again before any
// provider work has started. Session and permission changes never use it.
var ErrChatSelectionChanged = errors.New("agent session model selection no longer current")

// ProjectRuntime separates compute ownership from a chat's native execution.
// A caller must resolve the project and authorize the conversation first.
type ProjectRuntime interface {
	ProjectSandbox(ctx context.Context, user, projectID string, repos []reporef.SessionRepo) (*sandboxrecord.Resident, error)
	BindChat(context.Context, conversationapi.ChatBinding, agentapi.Agent, string) (map[string]string, error)
	CloseChat(context.Context, conversationapi.ChatBinding) error
	SessionClient(sessionID string) *gateway.ACPClient
	ResumeTurn(context.Context, conversationapi.ChatBinding, agentapi.Agent, string, *models.ChatExecution, func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
	RunChat(context.Context, conversationapi.ChatBinding, string, []models.PromptImage, *models.ChatExecution, func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error)
}
