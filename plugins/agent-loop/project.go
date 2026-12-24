package agentloop

import (
	"errors"
	"sync/atomic"

	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	executionapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	records "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

type Bindings = executionapi.Bindings

// Project owns a single installation's startup sequence. Only the live
// preview pointer is read by the concurrently running session provider.
type Project struct {
	in       Inputs
	refs     *references.Service
	reader   *history.Service
	live     *atomic.Pointer[preview.Service]
	bindings *Bindings
	sessions *sessionapp.Service
}

func (o Outputs) Connect(b Bindings) error {
	p := o.Project
	if p.bindings != nil {
		return errors.New("project bindings already installed")
	}
	if b.Artifacts != nil && (b.Artifacts.Service == nil || b.Artifacts.Reads == nil || b.Artifacts.Delivery == nil || b.Artifacts.BindWorkspace == nil) {
		return errors.New("incomplete artifact capabilities")
	}
	if b.Changes != nil && (b.Changes.Reader == nil || b.Changes.Bind == nil || b.Changes.Archive == nil || b.Changes.Retire == nil) {
		return errors.New("incomplete workspace observers")
	}
	if b.References == nil {
		b.References = chatref.Unavailable()
	}
	p.refs.UseReferences(b.References)
	p.reader.UseReferences(b.References)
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
	stores := conversationops.SessionStores{DB: in.DB, Queues: in.Queues, Turns: in.ExecutionRecords, Residents: in.ExecutionResidents}
	service := sessionapp.Open(stores, residents, in.Catalog, in.Repositories,
		sessionapp.WithReferences(p.refs),
		sessionapp.WithFileDeliveryReplies(in.FileDeliveryReplies), sessionapp.WithMembershipCheck(in.CheckMembership))
	workspaces.SetWorkspaceSessions(service)
	service.SetProjects(workspaces, residents)
	in.MCP.StoreInteraction = service.StoreInteraction
	in.MCP.SetWorkspaceTool(service.WorkspaceTools().Execute)
	if provider := p.bindings.Artifacts; provider != nil {
		service.SetDeliveries(provider.Reads)
		residents.Manager().SetArtifactUpload(provider.UploadScript)
	}
	if hooks := p.bindings.Changes; hooks != nil {
		residents.SetWorkspaceChanges(hooks.Resident)
		service.SetWorkspaceRetirement(hooks.Retire)
	}
	service.SetBlobStore(in.Blobs)
	p.sessions = service
	return service, nil
}

// StartPreview is called once sandboxes have reconciled.
func (p *Project) StartPreview(manager PreviewSandbox) (*browser.Service, *preview.Service, error) {
	if p.sessions == nil || manager == nil {
		return nil, nil, errors.New("preview requires open project sessions and a sandbox manager")
	}
	if p.live.Load() != nil {
		return nil, nil, errors.New("preview already started")
	}
	desktop, service := openPreview(p.in, manager)
	if provider := p.bindings.Artifacts; provider != nil {
		workspace := provider.BindWorkspace(service.ActiveWorkspace)
		p.in.MCP.SetArtifactPreviewHook(workspace.PinConversationArtifact)
		files := provider.Delivery(attachments.DeliveryOptions{
			Open: workspace.OpenArtifactSource, Commit: sandboxops.NewFileDelivery(p.in.DB, p.in.FileDeliveryReplies),
			CurrentTurn: p.sessions.CurrentArtifactTurn, Published: p.sessions.ArtifactDelivered,
		})
		p.in.MCP.SetArtifactFiles(mcp.NewArtifactFiles(files, records.MessageAttachment))
	}
	p.in.MCP.SetConversationHistoryProvider(p.reader)
	p.live.Store(service)
	return desktop, service, nil
}
