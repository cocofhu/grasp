package agentloop

import (
	"context"
	"errors"
	"io"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ActiveWorkspace checks the current allocation without waking a sandbox.
func (p *Project) ActiveWorkspace(ctx context.Context, id string) (attachments.Workspace, bool) {
	chat, sb := p.access.Allocation(ctx, id, "")
	if sb == nil || sb.Status != sandboxstate.SandboxStatusRunning || p.manager == nil {
		return attachments.Workspace{}, false
	}
	return attachments.Workspace{
		SessionID: chat.ID, WorkDir: chat.WorkDir,
		Reader: func(ctx context.Context) (func(context.Context, string) (io.ReadCloser, error), error) {
			return p.manager.ArtifactReader(ctx, sb.Name)
		},
	}, true
}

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
