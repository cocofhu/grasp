package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/browser"
	"github.com/cocofhu/grasp/internal/changes"
	changesapi "github.com/cocofhu/grasp/internal/changes/api"
	"github.com/cocofhu/grasp/internal/changes/api/capture"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codexlogin"
	"github.com/cocofhu/grasp/internal/config"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversation "github.com/cocofhu/grasp/internal/conversation/api/storage"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/identity"
	authhttp "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/installation"
	installationapi "github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/onboarding"
	"github.com/cocofhu/grasp/internal/opencodecatalog"
	"github.com/cocofhu/grasp/internal/plugin"
	preview "github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/projects"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/repositories"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/sandboxops/archive"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/share"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/internal/tokenledger"
)

type installationServices struct {
	sshKeyPath   string
	ledger       *tokenledger.Module
	artifacts    *artifact.Module
	host         *mcp.Host
	bundles      *gateway.BundleStore
	runtime      *gateway.RuntimeBundle
	blobs        blob.Store
	installation *installation.Service
	audit        *audit.Service
	credentials  *credential.Service
	repositories *repositories.Service
	logins       *runtime.CodexLoginHub
	loginManager *codexlogin.Module
	models       *modelconfig.Module
	shared       *agentcatalog.Shared
	catalog      *opencodecatalog.Store
	changes      *changes.Module
	settings     *installation.SettingsService
	agents       *agentcatalog.Service
}

func startInstallationServices(cfg *config.Config, db *gorm.DB) *installationServices {
	core := &installationServices{}
	core.ledger = tokenledger.New(db)
	if err := core.ledger.Start(filepath.Join(cfg.Storage.BlobsRoot, "token-ledger")); err != nil {
		log.Fatal().Err(err).Msg("open token ledger journal failed")
	}

	core.artifacts = artifact.New(db, cfg.Storage.MaxFileBytes)
	core.artifacts.Store.LockSession = conversation.NewRecords(db).LockSession
	core.artifacts.Start()
	core.host = mcp.NewHost(mcp.NewArtifactStore(core.artifacts.API()))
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

	var err error
	core.blobs, err = blob.NewFromConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("blob store init failed")
	}

	core.installation = installation.New(db)
	core.installation.Start()
	core.audit = audit.New(db)
	core.audit.Start()
	credentialRemoval := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	core.credentials = credential.New(db, credentialRemoval.RemoveCredential)
	core.credentials.Start()
	repositoryLifecycle := lifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db))
	core.repositories = repositories.New(db, core.credentials.ResolveGitValue, repositoryLifecycle)
	core.repositories.Start()
	core.logins = runtime.NewCodexLoginHub(nil)
	core.loginManager = codexlogin.New(core.credentials, core.logins, codexlogin.Config{
		RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
	})
	core.models = modelconfig.New(db)
	core.models.Start()

	core.shared = agentcatalog.NewShared(agentcatalog.DefaultSharedAgentRoot(cfg.Engine.ProfilesRoot), core.resolveModelConfiguration)
	// The catalog provides model choices; saved model configurations determine execution.
	core.catalog = opencodecatalog.New(cfg.Sandbox.OpenCodeCatalogURL)
	core.sshKeyPath = gateway.DataPlaneKeyPath(cfg.SecretsKeyFile())
	gateway.SetDataPlaneKeyFile(core.sshKeyPath)
	log.Info().Str("path", core.sshKeyPath).Msg("data-plane ssh key file")
	core.changes = changes.New(db, cfg.Storage.MaxFileBytes, changes.Owners{
		LockSpace: projects.LockSpace,
		Members:   workspaceChangeMembers,
	})
	core.settings = installation.NewSettingsService(db, nil, config.GetConfig)
	wireMCPAudit(core.host, core.audit)

	// Stage project configuration before publishing the bootstrap bundle.
	gateway.HomeBaseDir = cfg.Sandbox.WorkDir

	core.agents = agentcatalog.New(cfg.Engine.ProfilesRoot, agentcatalog.Options{
		Shared: core.shared, ValidateCapabilities: agentcapabilities.Validate,
		ResolveModelConfiguration: core.resolveModelConfiguration,
		ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
			_, err := core.resolveModelBinding(backend, binding)
			return err
		},
	})
	core.agents.Start()
	return core
}

type projectServices struct {
	sandboxes     *resident.Service
	service       *projects.Service
	sessions      *sessionapp.Service
	issues        *preview.Issues
	plugins       *plugin.Host
	changes       changesapi.Reader
	sweeper       *resident.Sweeper
	browser       *browser.Service
	preview       *preview.Service
	notifications *notification.Service
}

func startProjectServices(ctx context.Context, cfg *config.Config, db *gorm.DB, core *installationServices, sbxGateway *gateway.GatewayClient, installationID string) *projectServices {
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
	project.sandboxes = resident.New(db, sbxMgr, core.agents, core.host, resident.Options{
		MCPEndpoint:          cfg.Server.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(core.settings.Value(installationapi.KeySandboxIdleTTLMin)) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  core.settings.Value(installationapi.KeyMaxSandboxes),
		CredentialReferences: core.credentials.ResolveReferences,
		ModelBinding:         core.resolveModelBinding,
		SelectedCredential:   core.credentials.ResolveSelectedValue,
		GitCredential:        core.credentials.ResolveGitValue,
		Repository:           repositoryLookup,
	}, core.ledger.Writer())
	project.sandboxes.SetCodexLogins(core.logins)
	project.issues = preview.NewIssues(db, core.blobs)
	// The preview service resolves MCP bindings once both services are wired.
	var conversationMCPBinding func(string) (sandboxapi.PreviewBinding, bool)
	conversationHistory := history.New(conversation.NewRecords(db), func(sessionID string) (sandboxapi.PreviewBinding, bool) {
		if conversationMCPBinding == nil {
			return sandboxapi.PreviewBinding{}, false
		}
		return conversationMCPBinding(sessionID)
	})
	// Register resident teardown before any startup reconciliation can report a
	// missing sandbox and retire its chats.
	project.service = projects.New(db, core.repositories, project.sandboxes.AcquireProject, project.sandboxes.GitCredentialResolver())
	project.sandboxes.SetProjectValidator(project.service.Validate)
	project.sessions = sessionapp.New(db, project.sandboxes, core.agents, core.repositories)
	project.service.SetWorkspaceSessions(project.sessions)
	project.sessions.SetProjects(project.service, project.sandboxes)
	core.host.SetWorkspaceTool(project.sessions.WorkspaceTools().Execute)

	// Feature plugins load once the services behind their core capabilities
	// exist. Bind turn capture before restoring the session queues.
	project.plugins = plugin.NewHost()
	registerCapabilities(
		func() error { return artifactapi.References.Provide(project.plugins, artifact.References(db)) },
		func() error {
			return hostingapi.GitHubReferenceCapability.Provide(project.plugins, project.sessions.References.GitHubReferences())
		},
		func() error {
			return conversationapi.References.Provide(project.plugins, conversation.ReferenceIndex(project.sessions.Records))
		},
		func() error {
			return conversationapi.ReferenceHistory.Provide(project.plugins, project.sessions.References.ReferenceReader(conversationHistory))
		},
	)
	if err := project.plugins.Load(featurePlugins()...); err != nil {
		log.Fatal().Err(err).Msg("feature plugins")
	}
	var captureChanges capture.BindCapture

	if _, ok := changesapi.Feature.Get(project.plugins); ok {
		captureChanges, project.changes = core.changes.Bind, core.changes.Reader()
	}
	project.sandboxes.SetWorkspaceChanges(captureChanges)
	references := refapi.Bind(project.plugins)
	project.sessions.References.UseReferences(references)
	conversationHistory.UseReferences(references)
	core.settings.Bind(project.sandboxes)
	project.sessions.Records.Start()
	project.sessions.SetBlobStore(core.blobs)
	sandboxBackups, err := archive.New(cfg.SandboxBackup)
	if err != nil {
		log.Fatal().Err(err).Msg("sandbox backup storage")
	}
	project.sandboxes.SetBackupStore(sandboxBackups)
	project.sandboxes.SetBackupKeep(cfg.SandboxBackup.Keep)
	log.Info().Str("store", sandboxBackups.Kind()).Int("keep", cfg.SandboxBackup.Keep).Msg("sandbox recovery storage")
	// Reconcile DB ↔ gateway on boot and start the idle-TTL project.sweeper. The
	// gateway owns image lifecycle now, so there is no local image pre-pull.
	project.sandboxes.ReconcileOnStartup(context.Background())
	project.sessions.ReconcileSandboxReferences()

	project.sweeper = resident.NewSweeper(project.sandboxes)
	project.sweeper.Start(ctx)
	core.changes.Start(ctx)
	core.loginManager.Start(ctx)

	project.startPreview(cfg, db, core, sbxMgr)
	conversationMCPBinding = func(sessionID string) (sandboxapi.PreviewBinding, bool) {
		row, _, _, ok := project.preview.ConversationMCPBinding(sessionID)
		return row, ok
	}
	core.host.SetConversationHistoryProvider(conversationHistory)

	project.notifications = notification.New(db, conversation.NewRecords(db))
	project.notifications.Start()

	return project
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
		Agents: core.agents, Sessions: conversation.NewRecords(db),
		ShowDesktopURL: project.browser.ShowURL,
	})
	project.preview.Start()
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
	fileDelivery := core.artifacts.Store.NewDelivery(project.preview.OpenArtifactSource, sandboxops.NewFileDelivery(db))
	fileDelivery.CurrentTurn = project.sessions.CurrentArtifactTurn
	fileDelivery.Published = project.sessions.ArtifactDelivered
	core.host.SetArtifactFiles(mcp.NewArtifactFiles(artifact.DeliveryOf(fileDelivery), conversation.MessageAttachment))

	frameAncestors, _ := cfg.Server.FrameAncestorOrigins()
	githubDevice := credential.NewGitHubDeviceFlow(core.credentials, func() string { return config.GetConfig().GitHubOAuthClientID() })
	core.credentials.SetGitHubLoginLookup(githubDevice.LookupLogin)
	onboardingModels := onboarding.NewModelSelection(core.models.Configurations, core.models.Connections.ResolveConfiguration)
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
		Installation:        core.installation,
		Reporting:           reporting.New(db),
		Arts:                core.artifacts.API(),
		Agents:              core.agents,
		AgentWorkspace:      core.agents,
		SharedAgent:         core.shared,
		Dash:                reporting.NewDashboard(db, true),
		Sbx:                 project.sandboxes,
		Changes:             project.changes,
		Plugins:             project.plugins,
		Preview:             project.preview,
		Issues:              project.issues,
		Notifications:       project.notifications,
		MCP:                 core.host,
		Repositories:        core.repositories,
		Projects:            project.service,
		Conversation:        project.sessions,
		ConversationRefs:    project.sessions.References,
		Settings:            core.settings,
		Shutdown:            coord,
		Auth:                authHTTP,
		Browser:             project.browser,
		Audit:               core.audit,
		Credentials:         core.credentials,
		GitHubDevice:        githubDevice,
		CodexDevice:         credential.NewCodexDeviceFlow(core.credentials, cfg.CodexAuthBaseURL()),
		OpenCodeCatalog:     core.catalog,
		ModelConnections:    core.models.Connections,
		ModelConfigurations: core.models.Configurations,
		Embed:               share.EmbeddingFor(db),
		PublicAdvertise:     cfg.Server.PublicAdvertise,
		PreviewExpose:       cfg.PreviewExposePolicy(),
		FrameAncestors:      frameAncestors,
		InjectBundles:       core.bundles,
		Blobs:               core.blobs,
		Onboarding:          onboarding.New(core.agents, core.shared, onboardingModels),
		Team:                onboarding.NewTeam(core.installation, core.agents, onboardingModels),
	}
	wireArtifactMCPPersistence(core.host, h, project.preview)
	h.Maintenance = maintenanceHandler(coord, project.sessions.ActiveCount, project.sandboxes.PrepareInstallationMaintenance)
	return h, authHTTP
}

func stopServices(core *installationServices, project *projectServices, h *handlers.Handlers, authHTTP *authhttp.HTTP) {
	core.ledger.Stop()
	h.Stop()
	authHTTP.Stop()
	project.notifications.Stop()
	project.preview.Stop()
	project.sessions.Records.Stop()
	core.agents.Stop()
	core.host.Stop()
	if err := project.plugins.Stop(context.Background()); err != nil {
		log.Warn().Err(err).Msg("stop feature plugins")
	}
	core.models.Stop()
	core.repositories.Stop()
	core.credentials.Stop()
	core.audit.Stop()
	core.installation.Stop()
	core.artifacts.Stop()
}

func (core *installationServices) resolveModelBinding(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return modelrouting.Resolved{}, err
	}
	return core.models.Connections.ResolveConfiguration(backend, *binding)
}

func (core *installationServices) resolveModelConfiguration(binding *modelrouting.AgentBinding) (string, error) {
	if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
		return "", err
	}
	configuration, err := core.models.Configurations.Get(binding.ConfigurationID)
	if err != nil {
		return "", err
	}
	_, err = core.resolveModelBinding(string(configuration.Backend), binding)
	return string(configuration.Backend), err
}

func wireMCPAudit(host *mcp.Host, auditSvc *audit.Service) {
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

func registerCapabilities(providers ...func() error) {
	for _, provide := range providers {
		if err := provide(); err != nil {
			log.Fatal().Err(err).Msg("plugin capabilities")
		}
	}
}
