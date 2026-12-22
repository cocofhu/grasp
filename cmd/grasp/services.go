package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/conversationwire"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/browser"
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codexlogin"
	"github.com/cocofhu/grasp/internal/config"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/history"
	resourceops "github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/plugin"
	preview "github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/plugins/projects/workspaces"

	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/archive"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	"github.com/cocofhu/grasp/internal/share"
	"github.com/cocofhu/grasp/internal/shutdown"
	changesapi "github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type installationServices struct {
	services
	sshKeyPath string

	host         *mcp.Host
	bundles      *gateway.BundleStore
	runtime      *gateway.RuntimeBundle
	blobs        blob.Store
	credentials  *credential.Service
	repositories *repositories.Service
	logins       *runtime.CodexLoginHub
	loginManager *codexlogin.Module
}

func startInstallationServices(cfg *config.Config, components services) (*installationServices, error) {
	db := components.Storage.DB
	core := &installationServices{services: components, blobs: components.Storage.Blobs}
	core.host = mcp.NewHost(nil)
	core.host.Start()
	// Shared ConfigHome .tgz registry for gateway config.bundleUrl inject
	// (startup.sh extracts before agent start). Served at /sandbox-inject/:id.
	core.bundles = gateway.NewBundleStore()
	// New and cold-recreated guests fetch the bundled scripts and backend.
	// Running guests keep their installed Runtime.
	core.runtime = gateway.NewRuntimeBundle(cfg.SandboxRuntimeBundle())
	if _, _, err := core.runtime.Current(); err != nil {
		log.Warn().Err(err).Msg("sandbox runtime bundle unavailable; sandbox creation will fail until it exists")
	}

	credentialRemoval := resourceops.NewCredentialRemoval(db, credential.NewRemoval(db), core.Agent.DeleteConnectionsForCredential)
	core.credentials = credential.New(db, credentialRemoval.RemoveCredential)
	repositoryLifecycle := resourceops.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db))
	core.repositories = repositories.New(db, core.credentials.ResolveGitValue, repositoryLifecycle)
	core.logins = runtime.NewCodexLoginHub(nil)
	core.loginManager = codexlogin.New(core.credentials, core.logins, codexlogin.Config{
		RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
	})
	core.sshKeyPath = gateway.DataPlaneKeyPath(cfg.SecretsKeyFile())
	gateway.SetDataPlaneKeyFile(core.sshKeyPath)
	log.Info().Str("path", core.sshKeyPath).Msg("data-plane ssh key file")
	wireMCPAudit(core.host, core.Identity.Audit)

	// Stage project configuration before publishing the bootstrap bundle.
	gateway.HomeBaseDir = cfg.Sandbox.WorkDir

	return core, nil
}

type projectServices struct {
	sandboxes *resident.Service
	service   *projects.Service
	sessions  *sessionapp.Service
	issues    *preview.Issues
	plugins   *plugin.Host
	changes   changesapi.Reader
	sweeper   *resident.Sweeper
	browser   *browser.Service
	preview   *preview.Service
}

func startProjectServices(ctx context.Context, cfg *config.Config, db *gorm.DB, core *installationServices, sbxGateway *gateway.GatewayClient, installationID string) (*projectServices, error) {
	sandboxBackups, err := archive.New(cfg.SandboxBackup)
	if err != nil {
		return nil, fmt.Errorf("sandbox backup storage: %w", err)
	}
	project := &projectServices{}
	repositoryLookup := func(id string) (url, name, email, credentialID string, ok bool) {
		p, err := core.repositories.Get(id)
		if err != nil || p == nil {
			return "", "", "", "", false
		}
		return p.RepoURL, p.CommitName, p.CommitEmail, p.CredentialID, true
	}
	sbxMgr := gateway.NewManager(sbxGateway, gateway.ManagerOptions{
		InstallationID:    installationID,
		WorkspaceDir:      "/root/workspace",
		InstallHelpers:    true,
		InjectStore:       core.bundles,
		InjectAdvertise:   cfg.Server.MCPAdvertise,
		CreateTimeout:     cfg.SandboxCreateTimeout(),
		Blobs:             core.blobs,
		Runtime:           core.runtime,
		SSHKeyFile:        core.sshKeyPath,
		DataPlanePassword: sandboxrecords.NewRecords(db).DataPlanePassword,
	})
	log.Info().Str("default_runner", cfg.Sandbox.DefaultRunner).
		Int("runners", len(cfg.Sandbox.Runners)).Msg("sandbox connections configured")
	trimIdle, trimEvery, trimCache := cfg.SandboxMemoryTrim()
	project.sandboxes = resident.New(db, sbxMgr, core.Agent.Catalog, core.host, resident.Options{
		MCPEndpoint:          cfg.Server.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(core.Identity.Settings.Value(installationapi.KeySandboxIdleTTLMin)) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  core.Identity.Settings.Value(installationapi.KeyMaxSandboxes),
		CredentialReferences: core.credentials.ResolveReferences,
		ModelBinding:         core.Agent.ResolveModelBinding,
		SelectedCredential:   core.credentials.ResolveSelectedValue,
		GitCredential:        core.credentials.ResolveGitValue,
		Repository:           repositoryLookup,
	}, core.Identity.Usage.Writer())
	project.sandboxes.SetCodexLogins(core.logins)
	project.issues = preview.NewIssues(db, core.blobs)
	// The preview service resolves MCP bindings once both services are wired.
	var conversationMCPBinding func(string) (sandboxapi.PreviewBinding, bool)
	conversationHistory := history.New(core.Conversation.Records, func(sessionID string) (sandboxapi.PreviewBinding, bool) {
		if conversationMCPBinding == nil {
			return sandboxapi.PreviewBinding{}, false
		}
		return conversationMCPBinding(sessionID)
	})
	// Register resident teardown before any startup reconciliation can report a
	// missing sandbox and retire its chats.
	project.service = projects.New(db, core.repositories, project.sandboxes.AcquireProject, project.sandboxes.GitCredentialResolver())
	project.sandboxes.SetProjectValidator(project.service.Validate)
	project.sessions = sessionapp.New(db, project.sandboxes, core.Agent.Catalog, core.repositories, sessionapp.WithQueueStore(core.Conversation.Queues))
	project.service.SetWorkspaceSessions(project.sessions)
	project.sessions.SetProjects(project.service, project.sandboxes)
	core.host.SetWorkspaceTool(project.sessions.WorkspaceTools().Execute)

	// Feature plugins load once the services behind their core capabilities
	// exist. Bind turn capture before restoring the session queues.
	project.plugins = plugin.NewHost()
	if err := registerCapabilities(
		func() error {
			return capture.Workspace.Provide(project.plugins, capture.Inputs{DB: db, MaxBytes: cfg.Storage.MaxFileBytes, LockSpace: projects.LockSpace, Members: workspaceChangeMembers})
		},
		func() error {
			return artifactapi.Inputs.Provide(project.plugins, artifactapi.Storage{DB: db, MaxFileBytes: cfg.Storage.MaxFileBytes, LockSession: core.Conversation.Records.LockSession})
		},
		func() error {
			return hostingapi.GitHubReferenceCapability.Provide(project.plugins, project.sessions.References.GitHubReferences())
		},
		func() error {
			return conversationapi.References.Provide(project.plugins, conversation.ReferenceIndex(project.sessions.Records))
		},
		func() error {
			return conversationapi.ReferenceHistory.Provide(project.plugins, project.sessions.References.ReferenceReader(conversationHistory))
		},
	); err != nil {
		project.service.Stop()
		return nil, err
	}
	if err := project.plugins.Load(featurePlugins()...); err != nil {
		project.service.Stop()
		return nil, fmt.Errorf("feature plugins: %w", err)
	}
	if provider, ok := artifactapi.Provider.Get(project.plugins); ok {
		project.sessions.SetDeliveries(provider.Reads)
		core.host.BindArtifactStore(mcp.NewArtifactStore(provider.Service))
	}
	if observers, ok := capture.Observers.Get(project.plugins); ok {
		project.sandboxes.SetWorkspaceChanges(observers.Bind)
		project.sessions.SetWorkspaceRetirement(observers.Retire)
		project.changes = observers.Reader
	}
	references := conversationwire.BindReferences(project.plugins)
	project.sessions.References.UseReferences(references)
	conversationHistory.UseReferences(references)
	core.Identity.Settings.Bind(project.sandboxes)
	project.sessions.SetBlobStore(core.blobs)
	project.sandboxes.SetBackupStore(sandboxBackups)
	project.sandboxes.SetBackupKeep(cfg.SandboxBackup.Keep)
	log.Info().Str("store", sandboxBackups.Kind()).Int("keep", cfg.SandboxBackup.Keep).Msg("sandbox recovery storage")
	// Reconcile DB ↔ gateway on boot and start the idle-TTL project.sweeper. The
	// gateway owns image lifecycle now, so there is no local image pre-pull.
	project.sandboxes.ReconcileOnStartup(context.Background())
	project.sessions.ReconcileSandboxReferences()

	project.sweeper = resident.NewSweeper(project.sandboxes)
	core.loginManager.Start(ctx)

	project.startPreview(cfg, db, core, sbxMgr)
	conversationMCPBinding = func(sessionID string) (sandboxapi.PreviewBinding, bool) {
		row, _, _, ok := project.preview.ConversationMCPBinding(sessionID)
		return row, ok
	}
	core.host.SetConversationHistoryProvider(conversationHistory)

	return project, nil
}

func (project *projectServices) startPreview(cfg *config.Config, db *gorm.DB, core *installationServices, sbxMgr *gateway.Manager) {
	// In-sandbox VNC preview: dials each preview-capable sandbox's CDP/websockify.
	project.browser = browser.New(sbxMgr, browser.Config{
		MaxTabs:             cfg.Browser.MaxTabs,
		MaxTabsPerContainer: cfg.Browser.MaxTabsPerContainer,
		TabIdleTTL:          cfg.TabIdleTTL(),
		ContainerIdleTTL:    cfg.ContainerIdleTTL(),
		DesktopIdleTTL:      cfg.DesktopIdleTTL(),
	})
	project.browser.Start()
	log.Info().Int("max_tabs", cfg.Browser.MaxTabs).Msg("in-sandbox vnc preview enabled")

	project.preview = preview.New(db, sbxMgr, preview.Options{
		Agents: core.Agent.Catalog, Sessions: core.Conversation.Records,
		ShowDesktopURL: project.browser.ShowURL,
	})
	core.host.SetArtifactPreviewHook(project.preview.PinConversationArtifact)
	previewExposePolicy := cfg.PreviewExposePolicy()
	for _, s := range previewExposePolicy.Summaries() {
		ev := log.Info().Str("connection", s.ConnID).Str("strategy", s.Strategy)
		if s.BaseURL != "" {
			ev = ev.Str("base_url", s.BaseURL)
		}
		ev.Msg("preview expose strategy configured")
	}
	core.host.SetPreviewStore(project.preview)
	core.host.SetPreviewSandboxOps(project.preview)
	core.host.SetPreviewExposePolicy(previewExposePolicy)
}

func newHTTPHandlers(cfg *config.Config, db *gorm.DB, authModule identity.AuthModule, core *installationServices, project *projectServices, coord *shutdown.Coordinator) (*handlers.Handlers, *authhttp.HTTP) {
	provider, active := artifactapi.Provider.Get(project.plugins)
	if active {
		files := provider.Delivery(artifactapi.DeliveryOptions{Open: project.preview.OpenArtifactSource, Commit: sandboxops.NewFileDelivery(db), CurrentTurn: project.sessions.CurrentArtifactTurn, Published: project.sessions.ArtifactDelivered})
		core.host.SetArtifactFiles(mcp.NewArtifactFiles(files, conversation.MessageAttachment))
	}
	frameAncestors, _ := cfg.Server.FrameAncestorOrigins()
	githubDevice := credential.NewGitHubDeviceFlow(core.credentials, func() string { return config.GetConfig().GitHubOAuthClientID() })
	core.credentials.SetGitHubLoginLookup(githubDevice.LookupLogin)
	authHTTP := authhttp.NewHTTP(authModule.Ports)
	authHTTP.Start()
	h := &handlers.Handlers{
		PageHarness: handlers.PreviewPicker,
		Ping: func(ctx context.Context) error {
			sqlDB, err := db.DB()
			if err != nil {
				return err
			}
			return sqlDB.PingContext(ctx)
		},
		Installation:        core.Identity.Installation,
		Reporting:           reporting.New(db),
		Arts:                provider.Service,
		Agents:              core.Agent.Catalog,
		AgentWorkspace:      core.Agent.Catalog,
		SharedAgent:         core.Agent.Shared,
		Dash:                reporting.NewDashboard(db, true),
		Sbx:                 project.sandboxes,
		Changes:             project.changes,
		Plugins:             project.plugins,
		Preview:             project.preview,
		Issues:              project.issues,
		Notifications:       core.Conversation.Notifications,
		MCP:                 core.host,
		Repositories:        core.repositories,
		Projects:            project.service,
		Conversation:        project.sessions,
		ConversationRefs:    project.sessions.References,
		Settings:            core.Identity.Settings,
		Shutdown:            coord,
		Auth:                authHTTP,
		Browser:             project.browser,
		Audit:               core.Identity.Audit,
		Credentials:         core.credentials,
		GitHubDevice:        githubDevice,
		CodexDevice:         credential.NewCodexDeviceFlow(core.credentials, cfg.CodexAuthBaseURL()),
		OpenCodeCatalog:     core.Agent.OpenCode,
		ModelConnections:    core.Agent.Models.Connections,
		ModelConfigurations: core.Agent.Models.Configurations,
		Embed:               share.EmbeddingFor(db),
		PublicAdvertise:     cfg.Server.PublicAdvertise,
		PreviewExpose:       cfg.PreviewExposePolicy(),
		FrameAncestors:      frameAncestors,
		InjectBundles:       core.bundles,
		Blobs:               core.blobs,
		Onboarding:          core.Agent.Onboarding,
	}
	wireArtifactMCPPersistence(core.host, h, project.preview)
	h.Maintenance = maintenanceHandler(coord, project.sessions.ActiveCount, project.sandboxes.PrepareInstallationMaintenance)
	return h, authHTTP
}

func (project *projectServices) close() {
	project.sessions.StopQueueEdits()
	project.browser.Stop()
	project.service.Stop()
}

func (core *installationServices) close() {
	core.loginManager.Stop()

	core.host.Stop()

}

func wireMCPAudit(host *mcp.Host, auditSvc auditapi.Recorder) {
	host.SetAuditHook(func(sessionID, tool string, args map[string]any, resultText string, isError bool) {
		outcome := models.AuditOutcomeOK
		if isError {
			outcome = models.AuditOutcomeFail
		}
		// Structured payload; SecretMask applied inside Record.
		resultPayload := any(resultText)
		if len(resultText) > 2000 {
			resultPayload = resultText[:2000] + "…"
		}
		summary := mcp.DescribeMCPAudit(tool, args, resultText, isError)
		auditSvc.Record(auditapi.Record{
			Actor:        auditapi.SystemActor(), // MCP host has no Session
			CallerKind:   string(models.CallerKindSystem),
			Action:       models.AuditActionMCPCall,
			ResourceType: "mcp",
			ResourceID:   tool,
			SessionID:    sessionID,
			Outcome:      string(outcome),
			// Semantic summary from original args (before Record masks payload).
			// History is not backfilled; export emits the stored Summary as-is.
			Summary: summary.Text,
			Payload: map[string]any{
				"tool":       tool,
				"sessionId":  sessionID,
				"mcpSummary": map[string]any{"action": summary.Action, "detail": summary.Detail, "reason": summary.Reason},
				"arguments":  args,
				"result":     resultPayload,
				"isError":    isError,
			},
		})
	})
}

func maintenanceHandler(coord *shutdown.Coordinator, activeCount func() int, prepare func(context.Context) error) func(context.Context, bool) (map[string]any, error) {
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
		state["safeToStop"] = safe && maintenancePrepared
		if begin && safe {
			if err := prepare(ctx); err != nil {
				maintenancePrepared = false
				state["safeToStop"] = false
				return state, fmt.Errorf("archive interactive sandboxes: %w", err)
			}
			maintenancePrepared = true
			state["safeToStop"] = true
		}
		if begin && !safe {
			return state, fmt.Errorf("maintenance is draining; poll status, then POST again to archive idle interactive sandboxes")
		}
		return state, nil
	}
}

// workspaceChangeMembers supplies current membership even for an older chat.
func workspaceChangeMembers(db *gorm.DB, id string) ([]changesapi.Repo, error) {
	members, err := projects.ChangeMembers(db, id)
	if err != nil {
		return nil, err
	}
	repos := make([]changesapi.Repo, 0, len(members))
	for _, r := range members {
		if r.Ready {
			repos = append(repos, changesapi.Repo{Name: r.Name, RepoDirName: r.RepoDirName, BaseSHA: r.BaseSHA})
		}
	}
	return repos, nil
}

func registerCapabilities(providers ...func() error) error {
	for _, provide := range providers {
		if err := provide(); err != nil {
			return fmt.Errorf("plugin capabilities: %w", err)
		}
	}
	return nil
}
