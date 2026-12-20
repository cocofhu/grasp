// Command server boots the approving backend: config, logging, database +
// seed, the grasp-tool MCP host, the session service
// engine, and the HTTP/WS API.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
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
	"github.com/cocofhu/grasp/internal/conversationops"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/identity"
	authhttp "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/installation"
	installationapi "github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/logging"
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
	"github.com/cocofhu/grasp/internal/router"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/sandboxops/archive"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/internal/share"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/internal/tokenledger"
)

const (
	// shutdownHTTPTimeout bounds how long shutdown waits for in-flight HTTP
	// requests. It is also the grace shown on the draining banner.
	shutdownHTTPTimeout = 10 * time.Second
)

func main() {
	logging.Setup()
	// Capture termination before startup can expose readiness. Recovery may
	// still be running when the first signal arrives; keep it buffered for the
	// existing drain path once all shutdown dependencies have been initialized.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(quit)

	// Config: single YAML file (CONFIG_PATH, default "config.yaml"); on K8s
	// it is typically mounted from a ConfigMap at deploy time.
	cfgPath := os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}
	args := os.Args[1:]
	setupCode := len(args) > 0 && args[0] == "setup-code"
	if setupCode {
		args = args[1:]
	}
	if len(args) > 0 {
		cfgPath = args[0]
	}
	if err := config.Load(cfgPath); err != nil {
		log.Fatal().Err(err).Str("path", cfgPath).Msg("load config failed")
	}
	cfg := config.GetConfig()
	if setupCode {
		if err := printSetupCode(cfg); err != nil {
			log.Fatal().Err(err).Msg("issue installation code")
		}
		return
	}
	freshDirs := []string{cfg.Storage.BlobsRoot, cfg.Engine.ProfilesRoot, agentcatalog.DefaultSharedAgentRoot(cfg.Engine.ProfilesRoot)}
	if !cfg.SandboxBackup.S3.Enabled() {
		freshDirs = append(freshDirs, cfg.SandboxBackup.LocalDir)
	}
	db, err := database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation).OpenWithFiles(cfg.Database, filepath.Join(cfg.Storage.BlobsRoot, "payloads"), freshDirs...)
	if err != nil {
		log.Fatal().Err(err).Msg("open database failed")
	}
	defer func() { _ = database.Close(db) }()
	authModule := identity.NewAuth(db, config.GetConfig)
	authModule.Start()
	installationID, err := authModule.Ports.Installation.InstallationID(db.Statement.Context)
	if err != nil || installationID == "" {
		log.Fatal().Err(err).Msg("load Grasp installation identity")
	}
	sbxGateway, err := gateway.NewConfiguredGatewayClient(cfg.Sandbox)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid sandbox gateway configuration")
	}
	defer func() { _ = sbxGateway.Close() }()
	gatewayTimers := sbxGateway.ConnectionTimers()
	gatewayTimers.Start()
	port := strconv.Itoa(cfg.Server.Port)
	var app atomic.Pointer[http.Handler]
	srv := &http.Server{Handler: sbxGateway.WithMachineLinks(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if h := app.Load(); h != nil {
			(*h).ServeHTTP(w, req)
			return
		}
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))}
	if cfg.Sandbox.UsesRunner() {
		serveHTTP(srv, port)
	}
	waitSandboxGatewayReady(cfg, sbxGateway)
	go logSandboxGatewayEnvironment(sbxGateway)

	// At-rest secret encryption reads its key from the live config (security.
	// secrets_key, with GRASP_SECRETS_KEY env override) so installation credentials
	// stay encrypted in the DB and the key is managed like any other config value.
	// Without one, non-production servers fall back to a key file beside the DB.
	fallbackKey := secretsKeyFallback(cfg)
	crypto.SetKeySource(func() string {
		c := config.GetConfig()
		if c != nil && c.SecretsKey() != "" {
			return c.SecretsKey()
		}
		return fallbackKey
	})

	// Reload on ConfigMap writes. Values captured below at boot
	// (port, db, provider options) need a restart; the watcher logs a warning
	// when those change so ops know to roll the pod.
	var configWatcher config.Watcher
	if err := configWatcher.Start(context.Background(), cfgPath); err != nil {
		log.Warn().Err(err).Msg("config watcher failed to start (hot-reload disabled)")
	}

	gin.SetMode(gin.ReleaseMode)

	ledgerModule := tokenledger.New(db)
	if err := ledgerModule.Start(filepath.Join(cfg.Storage.BlobsRoot, "token-ledger")); err != nil {
		log.Fatal().Err(err).Msg("open token ledger journal failed")
	}
	ledgerWriter := ledgerModule.Writer()

	artifactModule := artifact.New(db, cfg.Storage.MaxFileBytes)
	artifactModule.Store.LockSession = conversation.NewRecords(db).LockSession
	artifactModule.Start()
	host := mcp.NewHost(mcp.NewArtifactStore(artifactModule.API()))
	host.Start()
	// Shared ConfigHome .tgz registry for gateway config.bundleUrl inject
	// (startup.sh extracts before agent start). Served at /sandbox-inject/:id.
	injectStore := gateway.NewBundleStore()
	// Grasp's in-sandbox runtime (scripts + backend + preview-inject), served
	// to new sandboxes at start and pushed to running ones (EnsureRuntime).
	runtimeBundle := gateway.NewRuntimeBundle(cfg.SandboxRuntimeBundle())
	if _, _, err := runtimeBundle.Current(); err != nil {
		log.Warn().Err(err).Msg("sandbox runtime bundle unavailable; sandbox creation will fail until it exists")
	}

	blobStore, err := blob.NewFromConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("blob store init failed")
	}

	installationSvc := installation.New(db)
	installationSvc.Start()
	auditSvc := audit.New(db)
	auditSvc.Start()
	credentialRemoval := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	credentialSvc := credential.New(db, credentialRemoval.RemoveCredential)
	credentialSvc.Start()
	repositoryLifecycle := lifecycle.NewRepositoryLifecycle(db, repositories.NewRows(db), projects.NewRepositoryReferences(db))
	repositorySvc := repositories.New(db, credentialSvc.ResolveGitValue, repositoryLifecycle)
	repositorySvc.Start()
	repositoryLookup := func(id string) (name, email, credentialID string, ok bool) {
		p, err := repositorySvc.Get(id)
		if err != nil || p == nil {
			return "", "", "", false
		}
		return p.CommitName, p.CommitEmail, p.CredentialID, true
	}
	codexLogins := runtime.NewCodexLoginHub(nil)
	codexLoginMgr := codexlogin.New(credentialSvc, codexLogins, codexlogin.Config{
		RefreshLead: cfg.CodexRefreshLead(), CheckInterval: cfg.CodexCheckInterval(), AuthBaseURL: cfg.CodexAuthBaseURL(),
	})
	modelConfigModule := modelconfig.New(db)
	modelConfigModule.Start()
	modelConnectionSvc := modelConfigModule.Connections
	modelConfigurationSvc := modelConfigModule.Configurations
	resolveModelBinding := func(backend string, binding *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
			return modelrouting.Resolved{}, err
		}
		return modelConnectionSvc.ResolveConfiguration(backend, *binding)
	}
	resolveModelConfiguration := func(binding *modelrouting.AgentBinding) (string, error) {
		if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
			return "", err
		}
		configuration, err := modelConfigurationSvc.Get(binding.ConfigurationID)
		if err != nil {
			return "", err
		}
		_, err = resolveModelBinding(string(configuration.Backend), binding)
		return string(configuration.Backend), err
	}
	sharedAgentSvc := agentcatalog.NewShared(agentcatalog.DefaultSharedAgentRoot(cfg.Engine.ProfilesRoot), resolveModelConfiguration)
	// The catalog provides model choices; saved model configurations determine execution.
	openCodeCatalog := opencodecatalog.New(cfg.Sandbox.OpenCodeCatalogURL)
	sshKeyPath := gateway.DataPlaneKeyPath(cfg.SecretsKeyFile())
	gateway.SetDataPlaneKeyFile(sshKeyPath)
	log.Info().Str("path", sshKeyPath).Msg("data-plane ssh key file")
	changes := changes.New(db, cfg.Storage.MaxFileBytes, changes.Owners{
		LockSpace: projects.LockSpace,
		Members:   workspaceChangeMembers,
	})
	settingsSvc := installation.NewSettingsService(db, nil, config.GetConfig)
	maxSandboxes := settingsSvc.Value(installationapi.KeyMaxSandboxes)
	embedStore := share.EmbeddingFor(db)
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

	// Where per-sandbox ConfigHome trees are staged before gateway bundleUrl /
	// SSH inject. Empty → OS temp dir (see config.Sandbox.WorkDir).
	gateway.HomeBaseDir = cfg.Sandbox.WorkDir

	agentSvc := agentcatalog.New(cfg.Engine.ProfilesRoot, agentcatalog.Options{
		Shared: sharedAgentSvc, ValidateCapabilities: agentcapabilities.Validate,
		ResolveModelConfiguration: resolveModelConfiguration,
		ValidateModelBinding: func(backend string, binding *modelrouting.AgentBinding) error {
			_, err := resolveModelBinding(backend, binding)
			return err
		},
	})
	agentSvc.Start()

	sbxMgr := gateway.NewManager(sbxGateway, gateway.ManagerOptions{
		InstallationID:    installationID,
		WorkspaceDir:      "/root/workspace",
		InstallHelpers:    true,
		InjectStore:       injectStore,
		InjectAdvertise:   cfg.Server.MCPAdvertise,
		CreateTimeout:     cfg.SandboxCreateTimeout(),
		Blobs:             blobStore,
		Runtime:           runtimeBundle,
		SSHKeyFile:        sshKeyPath,
		DataPlanePassword: sandboxrecords.NewRecords(db).DataPlanePassword,
	})
	log.Info().Str("default_gateway", cfg.Sandbox.DefaultGateway).
		Int("gateways", len(cfg.Sandbox.Gateways)).Msg("sandbox connections configured")
	trimIdle, trimEvery, trimCache := cfg.SandboxMemoryTrim()
	sbxSvc := resident.New(db, sbxMgr, agentSvc, host, resident.Options{
		MCPEndpoint:          cfg.Server.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(settingsSvc.Value(installationapi.KeySandboxIdleTTLMin)) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  maxSandboxes,
		CredentialReferences: credentialSvc.ResolveReferences,
		ModelBinding:         resolveModelBinding,
		SelectedCredential:   credentialSvc.ResolveSelectedValue,
		GitCredential:        credentialSvc.ResolveGitValue,
		Repository:           repositoryLookup,
	}, ledgerWriter)
	sbxSvc.SetCodexLogins(codexLogins)
	issueSvc := preview.NewIssues(db, blobStore)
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
	projectSvc := projects.New(db, repositorySvc, sbxSvc.AcquireProject, sbxSvc.GitCredentialResolver())
	sbxSvc.SetProjectValidator(projectSvc.Validate)
	conversationSvc := sessionapp.New(db, sbxSvc, agentSvc, repositorySvc)
	projectSvc.SetWorkspaceSessions(conversationSvc)
	conversationSvc.SetProjects(projectSvc, sbxSvc)
	host.SetWorkspaceTool(conversationSvc.WorkspaceTools().Execute)

	// Feature plugins load once the services behind their core capabilities
	// exist. Bind turn capture before restoring the session queues.
	plugins := plugin.NewHost()
	registerCapabilities(
		func() error { return artifactapi.References.Provide(plugins, artifact.References(db)) },
		func() error {
			return hostingapi.GitHubReferenceCapability.Provide(plugins, conversationSvc.References.GitHubReferences())
		},
		func() error {
			return conversationapi.References.Provide(plugins, conversation.ReferenceIndex(conversationSvc.Records))
		},
		func() error {
			return conversationapi.ReferenceHistory.Provide(plugins, conversationSvc.References.ReferenceReader(conversationHistory))
		},
	)
	if err := plugins.Load(featurePlugins()...); err != nil {
		log.Fatal().Err(err).Msg("feature plugins")
	}
	var captureChanges capture.BindCapture
	var changesReader changesapi.Reader
	if _, ok := changesapi.Feature.Get(plugins); ok {
		captureChanges, changesReader = changes.Bind, changes.Reader()
	}
	sbxSvc.SetWorkspaceChanges(captureChanges)
	references := refapi.Bind(plugins)
	conversationSvc.References.UseReferences(references)
	conversationHistory.UseReferences(references)
	settingsSvc.Bind(sbxSvc)
	conversationSvc.Records.Start()
	conversationSvc.SetBlobStore(blobStore)
	sandboxBackups, err := archive.New(cfg.SandboxBackup)
	if err != nil {
		log.Fatal().Err(err).Msg("sandbox backup storage")
	}
	sbxSvc.SetBackupStore(sandboxBackups)
	sbxSvc.SetBackupKeep(cfg.SandboxBackup.Keep)
	log.Info().Str("store", sandboxBackups.Kind()).Int("keep", cfg.SandboxBackup.Keep).Msg("sandbox recovery storage")
	// Reconcile DB ↔ gateway on boot and start the idle-TTL sweeper. The
	// gateway owns image lifecycle now, so there is no local image pre-pull.
	sbxSvc.ReconcileOnStartup(context.Background())
	conversationSvc.ReconcileSandboxReferences()
	sweeperCtx, stopSweeper := context.WithCancel(context.Background())
	sweeper := resident.NewSweeper(sbxSvc)
	sweeper.Start(sweeperCtx)
	changes.Start(sweeperCtx)
	codexLoginMgr.Start(sweeperCtx)

	// In-sandbox VNC preview: dials each preview-capable sandbox's CDP/websockify.
	browserSvc := browser.New(sbxMgr, browser.Config{
		MaxTabs:             cfg.Browser.MaxTabs,
		MaxTabsPerContainer: cfg.Browser.MaxTabsPerContainer,
		TabIdleTTL:          cfg.TabIdleTTL(),
		ContainerIdleTTL:    cfg.ContainerIdleTTL(),
		DesktopIdleTTL:      cfg.DesktopIdleTTL(),
	})
	browserSvc.Start()
	log.Info().Int("max_tabs", cfg.Browser.MaxTabs).Msg("in-sandbox vnc preview enabled")

	previewSvc := preview.New(db, sbxMgr, preview.Options{
		ServerProxy: cfg.Sandbox.UsesRunner(),
		Agents:      agentSvc, Sessions: conversation.NewRecords(db),
		ShowDesktopURL: browserSvc.ShowURL,
	})
	previewSvc.Start()
	conversationMCPBinding = func(sessionID string) (sandboxapi.PreviewBinding, bool) {
		row, _, _, ok := previewSvc.ConversationMCPBinding(sessionID)
		return row, ok
	}
	host.SetConversationHistoryProvider(conversationHistory)
	host.SetArtifactPreviewHook(previewSvc.PinConversationArtifact)
	previewExposePolicy := cfg.PreviewExposePolicy()
	for _, s := range previewExposePolicy.Summaries() {
		ev := log.Info().Str("connection", s.ConnID).Str("strategy", s.Strategy)
		if s.BaseURL != "" {
			ev = ev.Str("base_url", s.BaseURL)
		}
		ev.Msg("preview expose strategy configured")
	}
	host.SetPreviewStore(previewSvc)
	host.SetPreviewSandboxOps(previewSvc)
	host.SetPreviewBaseURL(cfg.Server.PublicAdvertise)
	host.SetPreviewProxyHardening(cfg.Sandbox.PreviewProxyHardening())
	host.SetPreviewExposePolicy(previewExposePolicy)

	notificationSvc := notification.New(db, conversation.NewRecords(db))
	notificationSvc.Start()

	coord := shutdown.New(shutdownHTTPTimeout)

	fileDelivery := artifactModule.Store.NewDelivery(previewSvc.OpenArtifactSource, sandboxops.NewFileDelivery(db))
	fileDelivery.CurrentTurn = conversationSvc.CurrentArtifactTurn
	fileDelivery.Published = conversationSvc.ArtifactDelivered
	host.SetArtifactFiles(mcp.NewArtifactFiles(artifact.DeliveryOf(fileDelivery), conversation.MessageAttachment))

	frameAncestors, _ := cfg.Server.FrameAncestorOrigins()
	githubDevice := credential.NewGitHubDeviceFlow(credentialSvc, func() string { return config.GetConfig().GitHubOAuthClientID() })
	credentialSvc.SetGitHubLoginLookup(githubDevice.LookupLogin)
	onboardingModels := onboarding.NewModelSelection(modelConfigurationSvc, modelConnectionSvc.ResolveConfiguration)
	authHTTP := authhttp.NewHTTP(authModule.Ports)
	authHTTP.Start()
	var pageHarness handlers.PageHarness
	if cfg.Sandbox.UsesRunner() {
		pageHarness = handlers.PreviewPicker
	}
	h := &handlers.Handlers{
		PageHarness: pageHarness,
		Ping: func(ctx context.Context) error {
			sqlDB, err := db.DB()
			if err != nil {
				return err
			}
			return sqlDB.PingContext(ctx)
		},
		Installation:   installationSvc,
		Reporting:      reporting.New(db),
		Arts:           artifactModule.API(),
		Agents:         agentSvc,
		AgentWorkspace: agentSvc,
		SharedAgent:    sharedAgentSvc,
		Dash:           reporting.NewDashboard(db, true),
		Sbx:            sbxSvc,
		Changes:        changesReader,
		Plugins:        plugins,
		Preview:        previewSvc,
		Issues:         issueSvc,
		Notifications:  notificationSvc,
		MCP:            host,
		Repositories:   repositorySvc, Projects: projectSvc, Conversation: conversationSvc, ConversationRefs: conversationSvc.References,
		Settings:            settingsSvc,
		Shutdown:            coord,
		Auth:                authHTTP,
		Browser:             browserSvc,
		Audit:               auditSvc,
		Credentials:         credentialSvc,
		GitHubDevice:        githubDevice,
		CodexDevice:         credential.NewCodexDeviceFlow(credentialSvc, cfg.CodexAuthBaseURL()),
		OpenCodeCatalog:     openCodeCatalog,
		ModelConnections:    modelConnectionSvc,
		ModelConfigurations: modelConfigurationSvc,
		Embed:               embedStore,
		PublicAdvertise:     cfg.Server.PublicAdvertise,
		PreviewExpose:       previewExposePolicy,
		FrameAncestors:      frameAncestors,
		InjectBundles:       injectStore,
		Blobs:               blobStore,
		Onboarding:          onboarding.New(agentSvc, sharedAgentSvc, onboardingModels),
		Team:                onboarding.NewTeam(installationSvc, agentSvc, onboardingModels),
	}
	wireArtifactMCPPersistence(host, h, previewSvc)
	var maintenancePrepared atomic.Bool
	var maintenanceMu sync.Mutex
	h.Maintenance = func(ctx context.Context, begin bool) (map[string]any, error) {
		maintenanceMu.Lock()
		defer maintenanceMu.Unlock()
		if begin {
			coord.BeginDraining()
		}
		state := map[string]any{"draining": coord.IsDraining(), "conversationTurns": conversationSvc.ActiveCount()}
		safe := coord.IsDraining() && conversationSvc.ActiveCount() == 0
		state["safeToStop"] = safe && maintenancePrepared.Load()
		if begin && safe {
			if err := sbxSvc.PrepareInstallationMaintenance(ctx); err != nil {
				state["safeToStop"] = false
				return state, fmt.Errorf("archive interactive sandboxes: %w", err)
			}
			maintenancePrepared.Store(true)
			state["safeToStop"] = true
		}
		if begin && !safe {
			return state, fmt.Errorf("maintenance is draining; poll status, then POST again to archive idle interactive sandboxes")
		}
		return state, nil
	}
	sshKeys := identity.NewSSHKeys(db, config.GetConfig)
	h.SSHKeys = sshKeys
	sshGateway, sshGatewayInfo, err := startSSHGateway(cfg.SSHGateway, sshKeys, sbxSvc, projectSSHAudit(sbxSvc.Get, auditSvc))
	if err != nil {
		log.Fatal().Err(err).Msg("ssh gateway")
	}
	h.SSHGateway = sshGatewayInfo
	h.Start()
	r := router.New(h, config.GetConfig)
	if err := plugins.Start(context.Background()); err != nil {
		log.Fatal().Err(err).Msg("start feature plugins")
	}
	var public http.Handler = r
	// Agent MCP clients hold a tool-list SSE stream open for the whole run.
	srv.RegisterOnShutdown(host.CloseToolStreams)

	log.Info().Str("port", port).
		Str("config_path", cfgPath).Msg("approving server starting")

	app.Store(&public)
	if !cfg.Sandbox.UsesRunner() {
		serveHTTP(srv, port)
	}
	// Resume cold residents only after their bootstrap/MCP URLs are reachable.
	// Retry pending chat releases after restart and on each recovery sweep.
	conversationRecovery := conversationops.NewRecoveryProcess(sbxSvc, func() {
		conversationSvc.RecoverSessions(sweeperCtx)
	})
	conversationRecovery.Start(sweeperCtx)

	sig := <-quit
	log.Info().Str("signal", sig.String()).Msg("signal received")

	coord.BeginDraining()
	log.Info().Msg("drain started")

	// Stop admitting new work. Queued runs stay queued and running drivers
	// requeue at their next node boundary, so the next process picks both up.

	// Sandboxes and ACP connections are left alone on purpose: closing an ACP
	// client makes the in-flight turn fail and discard its sandbox, while the
	// next process recovers session receipts and resumes pending turns.
	stopSweeper()
	conversationRecovery.Stop()
	codexLoginMgr.Stop()
	changes.Stop()
	sweeper.Stop()
	browserSvc.Stop()
	if sshGateway != nil {
		// IDEs reconnect on their own once the next process is up.
		_ = sshGateway.Stop()
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownHTTPTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn().Err(err).Msg("http server shutdown")
	}

	// Setup workers still hold project sandbox leases while commands run.
	projectSvc.Stop()

	// The Stop calls below only cancel loops and timers; none waits for node
	// goroutines. Exit without unwinding so those goroutines get no chance to
	// record failures for work the next process is about to resume.
	log.Info().Msg("exit")
	ledgerModule.Stop()
	h.Stop()
	authHTTP.Stop()
	notificationSvc.Stop()
	previewSvc.Stop()
	conversationSvc.Records.Stop()
	agentSvc.Stop()
	host.Stop()
	if err := plugins.Stop(context.Background()); err != nil {
		log.Warn().Err(err).Msg("stop feature plugins")
	}
	modelConfigModule.Stop()
	repositorySvc.Stop()
	credentialSvc.Stop()
	auditSvc.Stop()
	installationSvc.Stop()
	artifactModule.Stop()
	configWatcher.Stop()
	gatewayTimers.Stop()
	authModule.Stop()
	os.Exit(0)
}

// secretsKeyFallback loads or creates the auto-generated secrets key when none
// is configured; empty when a key is configured or the mode forbids a fallback.
func secretsKeyFallback(cfg *config.Config) string {
	if cfg == nil || cfg.SecretsKey() != "" {
		return ""
	}
	path := cfg.SecretsKeyFile()
	if path == "" {
		return ""
	}
	key, err := crypto.LoadOrCreateKeyFile(path)
	if err != nil {
		log.Warn().Err(err).Str("path", path).Msg("secrets key file unavailable; credentials cannot be saved")
		return ""
	}
	log.Warn().Str("path", path).Msg("no secrets key configured; using the generated key file (back it up with the database)")
	return key
}

func serveHTTP(srv *http.Server, port string) {
	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatal().Err(err).Str("port", port).Msg("listen failed")
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server exited")
		}
	}()
}

func waitSandboxGatewayReady(cfg *config.Config, gw *gateway.GatewayClient) {
	if cfg.Sandbox.UsesGatewayTransport() || cfg.Sandbox.UsesRunner() {
		log.Info().Msg("waiting for sandbox gateway transport readiness")
		ctx, cancel := context.WithTimeout(context.Background(), cfg.SandboxCreateTimeout())
		err := gw.WaitTransportReady(ctx)
		cancel()
		if err != nil {
			log.Fatal().Err(err).Msg("sandbox gateway transport not ready; startup reconciliation skipped")
		}
		return
	}
	if !cfg.Sandbox.PrivateEndpoints {
		return
	}
	// E2B restores private endpoints before the gateway starts listening.
	// Wait before starting the engine: startup reconciliation must never
	// mistake an unavailable gateway for destroyed provider guests.
	log.Info().Msg("waiting for private sandbox gateway readiness")
	ctx, cancel := context.WithTimeout(context.Background(), cfg.SandboxCreateTimeout())
	err := gw.WaitReady(ctx, "e2b")
	cancel()
	if err != nil {
		log.Fatal().Err(err).Msg("private sandbox gateway not ready; startup reconciliation skipped")
	}
}

// logSandboxGatewayEnvironment reports the image the gateway owns, since it is
// no longer part of the Grasp configuration. Failure is informational only.
func logSandboxGatewayEnvironment(gw *gateway.GatewayClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer gw.DiscoverDrivers(ctx)
	info, err := gw.Capabilities(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("sandbox gateway capabilities unavailable")
		return
	}
	profiles := make([]string, 0, len(info.Profiles))
	for name := range info.Profiles {
		profiles = append(profiles, name)
	}
	sort.Strings(profiles)
	log.Info().Str("driver", info.Driver).Str("default_image", info.DefaultImage).
		Strs("profiles", profiles).Msg("sandbox gateway environment")
}

func registerCapabilities(providers ...func() error) {
	for _, provide := range providers {
		if err := provide(); err != nil {
			log.Fatal().Err(err).Msg("plugin capabilities")
		}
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
