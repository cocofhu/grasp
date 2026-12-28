package agentloop

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// CurrentConversationTurn is resolved at invocation time, after Project.Open.
func (p *Project) CurrentConversationTurn(ctx context.Context, id string) (attachments.Turn, error) {
	if p.sessions == nil {
		return attachments.Turn{}, errors.New("project sessions are not open")
	}
	return p.sessions.CurrentConversationTurn(ctx, id)
}

func (p *Project) RequireTool(ctx context.Context, id, token, name string) error {
	return p.in.MCP.RequireTool(ctx, id, token, name)
}

func (p *Project) NotifySession(id string) { p.sessions.NotifySession(id) }
