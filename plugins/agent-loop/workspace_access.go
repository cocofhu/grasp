package agentloop

import (
	"context"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

// WorkspaceAccess supplies the two project services available after Open.
func (p *Project) WorkspaceAccess() (func(id, user string) (conversationapi.SessionRecord, error), changesapi.Workspaces) {
	if p.sessions == nil {
		return nil, nil
	}
	return p.sessions.SessionRecord, p.residents
}

// SessionAllocation exposes the live, owner-checked lookup only after Open.
func (p *Project) SessionAllocation() func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
	if p.sessions == nil {
		return nil
	}
	return p.access.Allocation
}
