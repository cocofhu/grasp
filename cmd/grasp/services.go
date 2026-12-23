package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	preview "github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

type installationServices struct {
	services
	runtimePlugins
	plugins *registry.Host
}

func startInstallationServices(ctx context.Context, cfg *config.Config, components services) (*installationServices, error) {
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	plugins, err := loadRuntime(host, config.NewBootstrap(ctx, cfg), components)
	if err != nil {
		return nil, fmt.Errorf("server plugins: %w", err)
	}
	if err := host.Start(ctx); err != nil {
		return nil, fmt.Errorf("start server plugins: %w", err)
	}
	plugins.Sandbox.ConfigureGateway()
	return &installationServices{services: components, runtimePlugins: plugins, plugins: host}, nil
}

type projectServices struct {
	sandboxes *resident.Service
	service   *projects.Service
	sessions  *sessionapp.Service
	plugins   *registry.Host
	changes   changesapi.Reader
	sweeper   *resident.Sweeper
	browser   *browser.Service
	preview   *preview.Service
}

func startProjectServices(ctx, workers context.Context, cfg *config.Config, core *installationServices, sbxGateway *gateway.GatewayClient, installationID string) (_ *projectServices, result error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	project := &projectServices{}
	project.sandboxes = core.Sandbox.OpenResidents(sbxGateway, installationID)
	// Register resident teardown before any startup reconciliation can report a
	// missing sandbox and retire its chats.
	project.service = core.Projects.Service.Open(project.sandboxes.AcquireProject)
	project.sandboxes.SetProjectValidator(project.service.Validate)
	project.sessions = core.AgentLoop.Sessions(project.sandboxes)
	defer func() {
		if result != nil {
			project.close()
		}
	}()
	project.service.SetWorkspaceSessions(project.sessions)
	project.sessions.SetProjects(project.service, project.sandboxes)
	core.Mcp.Host.StoreInteraction = project.sessions.StoreInteraction
	core.Mcp.Host.SetWorkspaceTool(project.sessions.WorkspaceTools().Execute)

	// Feature plugins load once the services behind their core capabilities
	// exist. Bind turn capture before restoring the session queues.
	project.plugins = registry.NewConfiguredHost(cfg.DecodePlugin)
	if err := loadFeatures(project.plugins, config.NewBootstrap(ctx, cfg), core.services, core.runtimePlugins); err != nil {
		return nil, fmt.Errorf("feature plugins: %w", err)
	}
	if provider, ok := attachments.Provider.Get(project.plugins); ok {
		project.sessions.SetDeliveries(provider.Reads)
		core.Mcp.Host.BindArtifactStore(mcp.NewArtifactStore(provider.Service))
	}
	if observers, ok := capture.Observers.Get(project.plugins); ok {
		project.sandboxes.SetWorkspaceChanges(observers.Bind)
		project.sessions.SetWorkspaceRetirement(observers.Retire)
		project.changes = observers.Reader
	}
	core.AgentLoop.BindReferences(project.plugins)
	core.Identity.Service.Settings.Bind(project.sandboxes)
	project.sessions.SetBlobStore(core.Storage.Blobs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	core.Sandbox.Reconcile(ctx, project.sandboxes)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	project.sessions.ReconcileSandboxReferences()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	project.sweeper = resident.NewSweeper(project.sandboxes)
	core.AgentLoop.StartLogins(workers)

	project.browser, project.preview = core.AgentLoop.StartPreview(project.sandboxes.Manager())
	return project, nil
}

func bindProjectHandlers(cfg *config.Config, core *installationServices, project *projectServices, coord *lifecycle.Coordinator) {
	provider, active := attachments.Provider.Get(project.plugins)
	if active {
		files := provider.Delivery(attachments.DeliveryOptions{Open: project.preview.OpenArtifactSource, Commit: sandboxops.NewFileDelivery(core.Storage.DB), CurrentTurn: project.sessions.CurrentArtifactTurn, Published: project.sessions.ArtifactDelivered})
		core.Mcp.Host.SetArtifactFiles(mcp.NewArtifactFiles(files, conversation.MessageAttachment))
	}

	h := core.Http.Handlers
	h.Arts = provider.Service
	h.Sbx = project.sandboxes
	h.Changes = project.changes
	h.Preview = project.preview
	h.Projects = project.service
	h.Conversation = project.sessions
	h.ConversationRefs = project.sessions.References
	h.Shutdown = coord
	h.Browser = project.browser
	h.PublicAdvertise = cfg.Server.PublicAdvertise
	wireArtifactMCPPersistence(core.Mcp.Host, h, project.preview)
	h.Maintenance = maintenanceHandler(coord, project.sessions.ActiveCount, project.sandboxes.PrepareInstallationMaintenance, project.sandboxes.CheckInstallationMaintenance)
}

func (project *projectServices) close() {
	project.sessions.StopQueueEdits()
	if project.browser != nil {
		project.browser.Stop()
	}
	project.service.Stop()
}

func (core *installationServices) close(ctx context.Context) error {
	return core.plugins.Stop(ctx)
}

func maintenanceHandler(coord *lifecycle.Coordinator, activeCount func() int, prepare, check func(context.Context) error) func(context.Context, bool) (map[string]any, error) {
	var maintenancePrepared bool
	var maintenanceMu sync.Mutex
	return func(ctx context.Context, begin bool) (map[string]any, error) {
		maintenanceMu.Lock()
		defer maintenanceMu.Unlock()
		if begin {
			coord.BeginDraining()
		}
		draining, turns := coord.IsDraining(), activeCount()
		state := map[string]any{"draining": draining, "conversationTurns": turns}
		safe := draining && turns == 0
		if !safe {
			maintenancePrepared = false
		}
		if !begin && maintenancePrepared && check(ctx) != nil {
			maintenancePrepared = false
		}
		state["safeToStop"] = safe && maintenancePrepared
		if begin && safe {
			if err := prepare(ctx); err != nil {
				maintenancePrepared = false
				state["safeToStop"] = false
				return state, fmt.Errorf("archive interactive sandboxes: %w", err)
			}
			turns = activeCount()
			state["conversationTurns"] = turns
			maintenancePrepared = turns == 0
			state["safeToStop"] = maintenancePrepared
		}
		if begin && !safe {
			return state, fmt.Errorf("maintenance is draining; poll status, then POST again to archive idle interactive sandboxes")
		}
		return state, nil
	}
}
