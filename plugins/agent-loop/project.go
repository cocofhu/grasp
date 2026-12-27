package agentloop

import (
	"errors"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	executionapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

type Bindings = executionapi.Bindings

// Project owns a single installation's startup sequence.
type Project struct {
	in        Inputs
	refs      *references.Service
	reader    *history.Service
	access    sessionapp.BindingLookup
	bindings  *Bindings
	sessions  *sessionapp.Service
	manager   *gateway.Manager
	residents changesapi.Workspaces
}

func (o Outputs) Connect(b Bindings) error {
	p := o.Project
	if p.bindings != nil {
		return errors.New("project bindings already installed")
	}
	if b.Artifacts != nil && (b.Artifacts.Service == nil || b.Artifacts.Reads == nil || b.Artifacts.Delivery == nil) {
		return errors.New("incomplete artifact capabilities")
	}
	if b.Changes != nil && (b.Changes.Bind == nil || b.Changes.Archive == nil || b.Changes.Retire == nil) {
		return errors.New("incomplete workspace observers")
	}
	if b.References == nil {
		b.References = chatref.Unavailable()
	}
	p.refs.UseReferences(b.References)
	p.bindings = &b
	return nil
}

type Workspaces interface {
	projectapi.Service
	SetWorkspaceSessions(projectapi.WorkspaceSessions)
}

type Residents interface {
	sessionapp.ConversationResidents
	sandboxops.ProjectRuntime
	changesapi.Workspaces
	SetWorkspaceChanges(capture.Resident)
	Manager() *gateway.Manager
}

// Open completes the bidirectional workspace/session wiring before recovery.
func (p *Project) Open(workspaces Workspaces, residents Residents) (*sessionapp.Service, error) {
	if p.bindings == nil {
		return nil, errors.New("missing project bindings")
	}
	if p.sessions != nil {
		return nil, errors.New("sessions already open")
	}
	if workspaces == nil || residents == nil {
		return nil, errors.New("missing workspace or sandbox service")
	}
	in := p.in
	stores := conversationops.SessionStores{References: p.refs, Repositories: in.Repositories, DB: in.DB, Queues: in.Queues, Turns: in.ExecutionRecords, Residents: in.ExecutionResidents, Usage: in.Usage}
	manager := residents.Manager()
	if manager == nil {
		return nil, errors.New("missing sandbox manager")
	}
	platform := p.access.PlatformAccess(in.DB, manager.Gateway())
	if err := in.MCP.BindPlatform(platform.BindCall); err != nil {
		return nil, err
	}
	service := sessionapp.Open(stores, residents, in.Catalog, nil, sessionapp.WithPlatform(platform, in.MCP.RequireTool),
		sessionapp.WithFileDeliveryReplies(in.FileDeliveryReplies), sessionapp.WithMembershipCheck(in.CheckMembership))
	workspaces.SetWorkspaceSessions(service)
	service.SetProjects(workspaces, residents)
	if provider := p.bindings.Artifacts; provider != nil {
		service.SetDeliveries(provider.Reads)
		p.manager = manager
		p.manager.SetArtifactUpload(provider.UploadScript)
	}
	if hooks := p.bindings.Changes; hooks != nil {
		p.residents = residents
		residents.SetWorkspaceChanges(hooks.Resident)
		service.SetWorkspaceRetirement(hooks.Retire)
	}
	service.SetBlobStore(in.Blobs)
	p.sessions = service
	return service, nil
}
