package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

type installationServices struct {
	services
	runtimePlugins
	plugins  *registry.Host
	features *registry.Host
}

func startInstallationServices(ctx context.Context, cfg *config.Config, components services) (*installationServices, error) {
	host := registry.NewConfiguredHost(cfg.DecodePlugin)
	plugins, err := loadRuntime(host, config.NewBootstrap(ctx, cfg), components)
	if err != nil {
		return nil, fmt.Errorf("server plugins: %w", err)
	}
	core := &installationServices{services: components, runtimePlugins: plugins, plugins: host, features: registry.NewConfiguredHost(cfg.DecodeCurrentPlugin)}
	if err := core.connectAndStart(ctx, cfg); err != nil {
		return nil, err
	}
	return core, nil
}

// Late dependencies and transport adapters must be complete before any node
// hook runs. An unsuccessful connection freezes both hosts. Feature workers
// still start separately after project reconciliation.
func (core *installationServices) connectAndStart(ctx context.Context, cfg *config.Config) error {
	if err := core.plugins.Assemble(func() error {
		return loadFeatures(core.features, config.NewBootstrap(ctx, cfg), core.services, core.runtimePlugins)
	}); err != nil {
		return fmt.Errorf("feature plugins: %w", err)
	}
	if err := core.plugins.Start(ctx); err != nil {
		return fmt.Errorf("start server plugins: %w", err)
	}
	core.Sandbox.ConfigureGateway()
	return nil
}

type projectServices struct {
	sandboxes   *resident.Service
	service     *projects.Service
	sessions    *sessionapp.Service
	plugins     *registry.Host
	sweeper     *resident.Sweeper
	preview     previewapi.Access
	stopPreview func()
	closeOnce   sync.Once
}

func startProjectServices(ctx, workers context.Context, core *installationServices, sbxGateway *gateway.GatewayClient, installationID string) (_ *projectServices, result error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	project := &projectServices{plugins: core.features}
	project.sandboxes = core.Sandbox.OpenResidents(sbxGateway, installationID)
	// Register resident teardown before any startup reconciliation can report a
	// missing sandbox and retire its chats.
	project.service = core.Projects.Service.Open(project.sandboxes.AcquireProject)
	project.service.SetMemberHooks(core.Identity.CheckMembership, func(ctx context.Context, actor, id, target, role string) error {
		return core.Identity.Service.Audit.Append(ctx, auditapi.Record{Actor: auditapi.ActorFromUsername(actor), Action: "project.member.change", ResourceType: "project", ResourceID: id, Payload: map[string]any{"account": target, "role": role}})
	})
	project.service.SetAccessAudit(func(ctx context.Context, event projectapi.AccessEvent) error {
		record := auditapi.Record{
			Actor: auditapi.ActorFromUsername(event.Actor), Action: event.Action,
			ResourceType: "project", ResourceID: event.ProjectID,
		}
		if event.Failed {
			record.Outcome = string(auditapi.AuditOutcomeFail)
		}
		if event.Operation != "" {
			record.Payload = map[string]any{"operation": event.Operation}
		}
		return core.Identity.Service.Audit.Append(ctx, record)
	})
	project.sandboxes.SetProjectValidator(project.service.Validate)
	project.service.SetServiceCheck(project.sandboxes.CheckServiceDependencies)
	project.sandboxes.SetProjectActive(project.service.ProjectActive)

	defer func() {
		if result != nil {
			project.close()
		}
	}()
	var err error
	project.sessions, err = core.AgentLoop.Project.Open(project.service, project.sandboxes)
	if err != nil {
		return nil, fmt.Errorf("connect project services: %w", err)
	}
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
	project.sandboxes.StartMetrics(workers, installationID, os.Getenv("GRASP_REDIS_URL"))
	core.Agent.Logins.Start(workers)

	manager := project.sandboxes.Manager()
	preview, stopPreview, err := core.Preview.Open(manager)
	project.preview, project.stopPreview = preview, stopPreview
	if err != nil {
		return nil, fmt.Errorf("start preview: %w", err)
	}
	project.sessions.SetPreviewRetirement(preview.CollectRetired)
	project.service.SetLifecycle(project.sandboxes.InspectProject, project.sandboxes.ApplyProject, preview.RetireProject)
	return project, nil
}

func (project *projectServices) httpRuntime(cfg *config.Config, coord *lifecycle.Coordinator, keys identityapi.SSHKeys) handlers.Runtime {
	return handlers.Runtime{
		Sandbox:         project.sandboxes,
		Projects:        project.service,
		Conversation:    project.sessions,
		Preview:         project.preview,
		Shutdown:        coord,
		Maintenance:     maintenanceHandler(coord, project.sessions.ActiveCount, project.sandboxes.PrepareInstallationMaintenance, project.sandboxes.CheckInstallationMaintenance),
		PublicAdvertise: cfg.Server.PublicAdvertise,
		SSHKeys:         keys,
	}
}

func (project *projectServices) close() {
	project.closeOnce.Do(func() {
		if project.sessions != nil {
			project.sessions.StopQueueEdits()
		}
		if project.stopPreview != nil {
			project.stopPreview()
		}
		project.service.Stop()
	})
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
