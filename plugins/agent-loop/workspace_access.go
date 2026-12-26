package agentloop

import (
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

// WorkspaceAccess supplies the two project services available after Open.
func (p *Project) WorkspaceAccess() (func(id, user string) (conversationapi.SessionRecord, error), changesapi.Workspaces) {
	if p.sessions == nil {
		return nil, nil
	}
	return p.sessions.SessionRecord, p.residents
}
