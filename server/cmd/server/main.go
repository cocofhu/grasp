// Command server boots the approving backend: config, logging, database +
// seed, the grasp-tool MCP host, the execution provider, the FSM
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
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/plugin"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"

	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/visitmodel"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/lifecycle"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	preview "github.com/cocofhu/grasp/internal/preview"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/workflow"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/browser"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codexlogin"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity"
	authhttp "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/inbox"
	"github.com/cocofhu/grasp/internal/logging"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/onboarding"
	"github.com/cocofhu/grasp/internal/opencodecatalog"
	"github.com/cocofhu/grasp/internal/pagebridge"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/router"
	"github.com/cocofhu/grasp/internal/run/attribution"
	"github.com/cocofhu/grasp/internal/run/sandboxrecovery"
	"github.com/cocofhu/grasp/internal/run/shareview"
	runowner "github.com/cocofhu/grasp/internal/run/workspaceowner"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/internal/share"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/cocofhu/grasp/internal/shutdown"
	soloowner "github.com/cocofhu/grasp/internal/solo/workspaceowner"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/soloflow"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/tokenledger"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/tokenledger/usageinput"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
	"github.com/cocofhu/grasp/internal/workflow/workspaceview"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

const mcpAuditNode = "mcp"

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
	if !cfg.SoloBackup.S3.Enabled() {
		freshDirs = append(freshDirs, cfg.SoloBackup.LocalDir)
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
	sbxGateway, err := sandbox.NewConfiguredGatewayClient(cfg.Sandbox)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid sandbox gateway configuration")
	}
	defer func() { _ = sbxGateway.Close() }()
	gatewayTimers := sbxGateway.ConnectionTimers()
	gatewayTimers.Start()
	waitSandboxGatewayReady(cfg, sbxGateway)
	go logSandboxGatewayEnvironment(sbxGateway)

	// At-rest secret encryption reads its key from the live config (security.
	// secrets_key, with GRASP_SECRETS_KEY env override) so workspace credentials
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

	ledgerModule := tokenledger.New(db, attribution.New(db))
	if err := ledgerModule.Start(filepath.Join(cfg.Storage.BlobsRoot, "token-ledger")); err != nil {
		log.Fatal().Err(err).Msg("open token ledger journal failed")
	}
	ledgerWriter := ledgerModule.Writer()

	artifactModule := artifact.NewWithFileSave(db, cfg.Storage.MaxFileBytes, sandboxops.NewArtifactFileSave(db))
	artifactModule.Start()
	artifactSvc := artifactModule.Legacy()
	workflowProducts := &workflowArtifactWriter{
		Service: artifactModule.API(), active: soloflow.WorkflowArtifactScope(db), sessions: solo.NewRecords(db),
	}
	artifactStore := mcp.NewArtifactStore(workflowProducts)
	host := mcp.NewHost(artifactStore)
	workflowProducts.host = host
	host.Start()
	// Outcome validation chain is DefaultThenRPC (see mcp.ChainedOutcomeValidator).
	// NewHost installs DefaultOutcomeValidator; wire business RPC later via
	// host.SetRPCOutcomeValidator(...). Default checks always run first.
	// Expose read-only run history to the list_run_history / get_history_detail
	// MCP tools so agent nodes can recall past executions and human feedback.
	runSvc := lifecycle.NewRunService(db)
	runSvc.Start()
	host.SetHistoryProvider(runSvc)
	host.SetReviewPhaseSource(func(runID string) bool {
		nodeID := host.ActiveNode(runID)
		if !host.ActiveCaps(runID).ReviewEnabled() {
			return false
		}
		var conv models.ReactConversation
		if db.Select("done").Where("run_id = ? AND node_id = ?", runID, nodeID).
			Order("iteration desc, id desc").First(&conv).Error != nil {
			return false
		}
		return !conv.Done
	})
	// Shared ConfigHome .tgz registry for gateway config.bundleUrl inject
	// (startup.sh extracts before agent start). Served at /sandbox-inject/:id.
	injectStore := sandbox.NewBundleStore()
	// Grasp's in-sandbox runtime (scripts + backend + preview-inject), served
	// to new sandboxes at start and pushed to running ones (EnsureRuntime).
	runtimeBundle := sandbox.NewRuntimeBundle(cfg.SandboxRuntimeBundle())
	if _, _, err := runtimeBundle.Current(); err != nil {
		log.Warn().Err(err).Msg("sandbox runtime bundle unavailable; sandbox creation will fail until it exists")
	}

	blobStore, err := blob.NewFromConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("blob store init failed")
	}

	workspaceSvc := workspace.New(db)
	workspaceSvc.Start()
	workspaceWorkflows := workspaceview.New(db)
	auditSvc := audit.New(db)
	auditSvc.Start()
	credentialRemoval := lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), modelconfig.DeleteConnectionsForCredential)
	credentialSvc := credential.New(db, credentialRemoval.RemoveCredential)
	credentialSvc.Start()
	projectRemoval := lifecycle.NewProjectRemoval(db, project.NewRowDeletion(db), workflow.NewProjectDefaultsCleaner(db))
	projectSvc := project.New(db, credentialSvc.ResolveGitValue, projectRemoval)
	projectSvc.Start()
	projectLookup := func(id string) (name, email, credentialID string, ok bool) {
		p, err := projectSvc.Get(id)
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
	resolveModelBinding := func(backend string, binding *modelrouting.Binding) (modelrouting.Resolved, error) {
		if err := modelrouting.ValidateConfigurationReference(binding); err != nil {
			return modelrouting.Resolved{}, err
		}
		return modelConnectionSvc.Resolve(backend, *binding)
	}
	resolveModelConfiguration := func(binding *modelrouting.Binding) (string, error) {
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
	sshKeyPath := sandbox.DataPlaneKeyPath(cfg.SecretsKeyFile())
	sandbox.SetDataPlaneKeyFile(sshKeyPath)
	log.Info().Str("path", sshKeyPath).Msg("data-plane ssh key file")
	sandboxToken := func(id string) string {
		id = strings.TrimSpace(id)
		if id == "" {
			return ""
		}
		var row models.Sandbox
		if err := db.Select("token").Where("name = ?", id).First(&row).Error; err != nil {
			return ""
		}
		return row.Token
	}
	changes := workspacechanges.New(db, cfg.Storage.MaxFileBytes, workspacechanges.Owners{
		RunEnabled: func(ctx context.Context, id string) (bool, error) { return runowner.Enabled(ctx, db, id) },
		LockRun:    runowner.Lock,
		LockSolo:   soloowner.Lock,
	})
	providerRegistry := runtime.NewProviderRegistry(host, runtime.Options{
		InstallationID: installationID,
		RecordUsage: func(req runtime.NodeReq, result *sandbox.ChatResult, err error) {
			phase := req.UsagePhase
			if phase == models.TokenLedgerPhaseUnset {
				phase = models.TokenLedgerPhaseProduction
			}
			usage, byModel := usageinput.Measurements(result.Usage, result.UsageByModel)
			ledgerWriter.Record(context.Background(), ledgerapi.Entry{
				ID: result.OpID, At: result.EndedAt, Source: ledgerapi.SourceWorkflow,
				Partial: result.StopReason == sandbox.ACPStopUnset || result.UsagePartial, WorkflowID: req.WorkflowID, WorkflowName: req.WorkflowName,
				RunID: req.RunID, NodeID: req.NodeID, NodeType: req.NodeType, Phase: ledgerapi.Phase(phase), Status: ledgerapi.Status(result.UsageStatus(err)),
				Usage: usage, ByModel: byModel,
			})
		},
		GatewayURL:           cfg.Sandbox.GatewayURL,
		GatewayAPIKey:        cfg.Sandbox.GatewayAPIKey,
		Gateway:              sbxGateway,
		Env:                  cfg.Sandbox.Env,
		ChatIdleTimeout:      cfg.ChatIdleTimeout(),
		NodeHardCap:          cfg.AgentNodeHardCap(),
		SandboxMaxAttempts:   cfg.Sandbox.MaxAttempts,
		SandboxRetryBackoff:  cfg.SandboxRetryBackoff(),
		SandboxCreateTimeout: cfg.SandboxCreateTimeout(),
		MCPEndpoint:          cfg.Server.MCPAdvertise,
		InjectStore:          injectStore,
		Runtime:              runtimeBundle,
		Blobs:                blobStore,
		SSHKeyFile:           sshKeyPath,
		DataPlanePassword:    sandboxToken,
		ProfilesRoot:         cfg.Engine.ProfilesRoot,
		SharedAgent: func() runtime.SharedAgentView {
			cfg := sharedAgentSvc.Get()
			mcp := make([]runtime.SharedMCPView, 0, len(cfg.MCP))
			for _, m := range cfg.MCP {
				mcp = append(mcp, runtime.SharedMCPView{
					Name: m.Name, URL: m.URL, Headers: m.Headers,
					Command: m.Command, Args: m.Args, Env: m.Env,
				})
			}
			return runtime.SharedAgentView{
				AcpBackend: cfg.AcpBackend, ModelBinding: cfg.ModelBinding,
				MCP: mcp,
				Env: cfg.Env,
				Layout: runtime.SharedLayoutView{
					ConfigRoot: cfg.Layout.ConfigRoot, WorkspaceDir: cfg.Layout.WorkspaceDir,
				},
				WorkDir: sharedAgentSvc.WorkDir(),
			}
		},
		CredentialKeys:       credentialSvc.CredentialEnvKeys,
		CredentialReferences: credentialSvc.ResolveReferences,
		ModelBinding:         resolveModelBinding,
		SelectedCredential:   credentialSvc.ResolveSelectedValue,
		GitCredential:        credentialSvc.ResolveGitValue,
		Project:              projectLookup,
		RunSandboxEnvForRun: func(runID string) []models.EnvEntry {
			var run models.Run
			if err := db.Select("sandbox_env").First(&run, "id = ?", runID).Error; err != nil {
				return nil
			}
			return run.SandboxEnv
		},
		PublicAdvertise: cfg.Server.PublicAdvertise,
		CodexLogins:     codexLogins,
	})
	providerRegistry.Start()
	var provider runtime.ExecProvider = providerRegistry
	// Platform settings: DB override layer over the read-only config file for
	// runtime-tunable scheduling params. Persisted values must be effective
	// before the engine dispatcher starts admitting queued runs.
	settingsSvc := workspace.NewSettingsService(db, nil, nil, config.GetConfig)
	maxSandboxes := settingsSvc.Value(workspaceapi.KeyMaxSandboxes)
	// Preview feedback is snapshotted into the run when its review resumes.
	issueSvc := preview.NewIssues(db, runSvc, blobStore)
	eng := engine.New(db, provider, host, artifactStore, maxSandboxes, ledgerWriter, modelConfigurationSvc, projectSvc, workflow.NewLaunchCatalog(db), preview.NewSessions(db), issueSvc)
	if err := eng.InitDialogueEpoch(); err != nil {
		log.Fatal().Err(err).Msg("init dialogue epoch")
	}
	eng.SetBlobStore(blobStore)
	eng.SetDefaultVarsLookup(workspaceWorkflows.Variables)
	eng.SetAuditRecorder(auditSvc.Record)
	pageHub := pagebridge.NewHub()
	eng.SetPageHub(pageHub)
	host.SetPageBridge(&pagebridge.Router{Hub: pageHub, Turns: eng})
	host.SetLiveUpdater(eng)
	runShareView := shareview.New(db)
	shareModule := share.New(db, share.RunReaders{
		Runs: runShareView, Gates: runShareView, Reviews: runShareView,
	}, func(entry share.AuditEntry) {
		auditSvc.Record(auditapi.Record{
			Actor: audit.ActorFromUsername(entry.ActorUsername), CallerKind: string(entry.CallerKind),
			Action: entry.Action, ResourceType: "gate_share", ResourceID: entry.NodeID,
			RunID: entry.RunID, NodeID: entry.NodeID, Outcome: string(models.AuditOutcomeOK),
			Summary: entry.Summary, Payload: entry.Payload,
		})
	})
	shareModule.Start()
	gateShareLinks := shareModule.Links()
	gateShareTickets := shareModule.Tickets()
	gateShareSessions := gateshare.NewPreviewSessionHub()
	embedStore := shareModule.Embedding()
	shareModule.SetInvalidationHook(func(tokenHashes []string) {
		for _, th := range tokenHashes {
			gateShareTickets.InvalidateByTokenHash(db.Statement.Context, th)
		}
		embedStore.InvalidateShare(db.Statement.Context, tokenHashes...)
		gateShareSessions.KickMany(tokenHashes)
		go eng.RetireVisitorLanesForTokenHashes(tokenHashes)
	})
	eng.SetShareRevoker(gateShareLinks.Revocations)
	host.SetAuditHook(func(runID, nodeID, tool string, args map[string]any, resultText string, isError bool) {
		outcome := models.AuditOutcomeOK
		if isError {
			outcome = models.AuditOutcomeFail
		}
		// Structured payload; SecretMask applied inside Record.
		resultPayload := any(resultText)
		if len(resultText) > 2000 {
			resultPayload = resultText[:2000] + "…"
		}
		node := strings.TrimSpace(nodeID)
		if node == mcpAuditNode {
			node = ""
		}
		summary := mcp.DescribeMCPAudit(tool, args, resultText, isError)
		auditSvc.Record(auditapi.Record{
			Actor:        audit.SystemActor(), // MCP host has no Session
			CallerKind:   string(models.CallerKindSystem),
			Action:       models.AuditActionMCPCall,
			ResourceType: "mcp",
			ResourceID:   tool,
			RunID:        runID,
			NodeID:       node,
			Outcome:      string(outcome),
			// Semantic summary from original args (before Record masks payload).
			// History is not backfilled; export emits the stored Summary as-is.
			Summary: summary.Text,
			Payload: map[string]any{
				"tool":       tool,
				"runId":      runID,
				"nodeId":     node,
				"mcpSummary": map[string]any{"action": summary.Action, "detail": summary.Detail, "reason": summary.Reason},
				"arguments":  args,
				"result":     resultPayload,
				"isError":    isError,
			},
		})
	})

	// Where per-sandbox ConfigHome trees are staged before gateway bundleUrl /
	// SSH inject. Empty → OS temp dir (see config.Sandbox.WorkDir).
	sandbox.HomeBaseDir = cfg.Sandbox.WorkDir

	agentSvc := agentcatalog.New(cfg.Engine.ProfilesRoot, agentcatalog.Options{
		Shared: sharedAgentSvc, ValidateCapabilities: nodereg.ValidateCapabilities,
		ResolveModelConfiguration: resolveModelConfiguration,
		ValidateModelBinding: func(backend string, binding *modelrouting.Binding) error {
			_, err := resolveModelBinding(backend, binding)
			return err
		},
	})
	agentSvc.Start()
	eng.SetAgents(agentSvc)
	sbxMgr := sandbox.NewManager(sbxGateway, sandbox.ManagerOptions{
		InstallationID:    installationID,
		WorkspaceDir:      "/root/workspace",
		InstallHelpers:    true,
		InjectStore:       injectStore,
		InjectAdvertise:   cfg.Server.MCPAdvertise,
		CreateTimeout:     cfg.SandboxCreateTimeout(),
		Blobs:             blobStore,
		Runtime:           runtimeBundle,
		SSHKeyFile:        sshKeyPath,
		DataPlanePassword: sandboxToken,
	})
	log.Info().Str("gateway", cfg.Sandbox.GatewayURL).Str("default_gateway", cfg.Sandbox.DefaultGateway).
		Int("named_gateways", len(cfg.Sandbox.Gateways)).Msg("sandbox connections configured")
	trimIdle, trimEvery, trimCache := cfg.SandboxMemoryTrim()
	sbxSvc := resident.New(db, sbxMgr, agentSvc, host, resident.Options{
		ProfilesRoot:         cfg.Engine.ProfilesRoot,
		MCPEndpoint:          cfg.Server.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(settingsSvc.Value(workspaceapi.KeySandboxIdleTTLMin)) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  maxSandboxes,
		SharedAgent:          sharedAgentSvc,
		CredentialReferences: credentialSvc.ResolveReferences,
		CredentialKeys:       credentialSvc.CredentialEnvKeys,
		ModelBinding:         resolveModelBinding,
		SelectedCredential:   credentialSvc.ResolveSelectedValue,
		GitCredential:        credentialSvc.ResolveGitValue,
		Project:              projectLookup,
	}, ledgerWriter)
	sbxSvc.SetCodexLogins(codexLogins)
	// Conversation history resolves Solo MCP bindings through the preview
	// service, which is assembled after Solo.
	var soloMCPBinding func(string) (sandboxapi.PreviewBinding, bool)
	conversationHistory := history.New(db, func(runID string) (sandboxapi.PreviewBinding, bool) {
		if soloMCPBinding == nil {
			return sandboxapi.PreviewBinding{}, false
		}
		return soloMCPBinding(runID)
	})
	// Register resident teardown before any startup reconciliation can report a
	// missing sandbox. Older releases could leave active sessions dangling.
	soloSvc := solosession.NewSoloService(db, sbxSvc, agentSvc, projectSvc)
	workflowTools := workflowMCP{Host: host, completion: soloflow.WorkflowCompletionPermission(db), sessions: solo.NewRecords(db)}
	host.SetOutcomePermissionSource(workflowTools.OutcomePermission)
	soloSvc.SetWorkflowTools(workflowTools)
	eng.Sessions = workflowSessions{solo: soloSvc, artifacts: artifactSvc}
	eng.SessionRecords = runmodule.NewSessionExecution(db)
	eng.SessionRunsEnabled = func() bool { return config.GetConfig().Engine.SessionRuns }
	// Feature plugins load once the services behind their core capabilities
	// exist. Turn capture is bound before the engine dispatches any run.
	plugins := plugin.NewHost()
	for _, provide := range []func() error{
		func() error { return artifactapi.References.Provide(plugins, artifact.References(db)) },
		func() error { return hostingapi.GitHubReferenceCapability.Provide(plugins, soloSvc.GitHubReferences()) },
		func() error { return soloapi.References.Provide(plugins, solo.ReferenceIndex(soloSvc.Records)) },
		func() error {
			return soloapi.ReferenceHistory.Provide(plugins, soloSvc.ReferenceReader(conversationHistory))
		},
	} {
		if err := provide(); err != nil {
			log.Fatal().Err(err).Msg("plugin capabilities")
		}
	}
	if err := plugins.Load(featurePlugins()...); err != nil {
		log.Fatal().Err(err).Msg("feature plugins")
	}
	var captureChanges workspacechanges.BindCapture
	var changesReader changesapi.Reader
	if _, ok := changesapi.Feature.Get(plugins); ok {
		captureChanges, changesReader = changes.Bind, changes.Reader()
	}
	providerRegistry.SetWorkspaceChanges(captureChanges)
	sbxSvc.SetWorkspaceChanges(captureChanges)
	references := refapi.Bind(plugins, refapi.Bindings{})
	soloSvc.UseReferences(references)
	conversationHistory.UseReferences(references)
	eng.Start()
	soloSvc.Records.Start()
	soloSvc.SetBlobStore(blobStore)
	soloBackups, err := solobackup.New(cfg.SoloBackup)
	if err != nil {
		log.Fatal().Err(err).Msg("solo backup storage")
	}
	soloSvc.SetBackupStore(soloBackups)
	sbxSvc.SetBackupKeep(cfg.SoloBackup.Keep)
	log.Info().Str("store", soloBackups.Kind()).Int("keep", cfg.SoloBackup.Keep).Msg("sandbox recovery storage")
	eng.SetReferencePinner(soloSvc)
	// Let the exec provider record per-run node sandboxes in the same store so
	// they show up in the sandbox UI alongside Solo sandboxes.
	if rr, ok := provider.(runtime.SandboxRegistrar); ok {
		rr.SetSandboxRegistry(sandboxops.NewRunRegistry(sbxSvc))
	}
	if preparer, ok := provider.(runtime.SandboxRecoveryPreparer); ok {
		sbxSvc.SetRunRecoveryPreparer(sandboxops.NewRunRecovery(sandboxrecovery.New(db), sbxSvc.RunRecoveryAgent, preparer))
	}
	// Reconcile DB ↔ gateway on boot and start the idle-TTL sweeper. The
	// gateway owns image lifecycle now, so there is no local image pre-pull.
	sbxSvc.ReconcileOnStartup(context.Background(), eng.AdoptedSandboxes())
	soloSvc.ReconcileSandboxReferences()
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

	settingsSvc.Bind(eng, sbxSvc)

	sandboxModule := sandboxrecords.New(db)
	sandboxModule.Start()
	previewSvc := preview.New(db, sbxMgr, preview.Options{
		Agents: agentSvc, Runs: runSvc, Sandboxes: sandboxModule.PreviewRecords,
		ShowDesktopURL: browserSvc.ShowURL,
	})
	previewSvc.Start()
	soloMCPBinding = func(runID string) (sandboxapi.PreviewBinding, bool) {
		row, _, _, ok := previewSvc.SoloMCPBinding(runID)
		return row, ok
	}
	host.SetConversationHistoryProvider(conversationHistory)
	wireArtifactMCPPersistence(host, db, runSvc, previewSvc)
	host.SetSoloArtifactPreviewHook(previewSvc.PinSoloArtifact)
	previewExposePolicy := cfg.PreviewExposePolicy()
	for _, s := range previewExposePolicy.Summaries() {
		conn := s.ConnID
		if conn == "" {
			conn = "legacy"
		}
		ev := log.Info().Str("connection", conn).Str("strategy", s.Strategy)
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

	eng.SetRunFailureAggregator(runSvc)

	notificationSvc := notification.New(db, runSvc)
	notificationSvc.Start()

	coord := shutdown.New(shutdownHTTPTimeout)

	workflowRemoval := lifecycle.NewWorkflowRemoval(
		db,
		runmodule.NewWorkflowRunDeletion(db),
		artifact.NewWorkflowArtifactDeletion(db),
		workflow.NewDefinitionDeletion(db),
	)
	wfSvc := workflow.New(db, projectSvc, agentSvc, nodereg.ValidateNodeTypes, workflowRemoval.RemoveWorkflow)
	wfSvc.Start()

	fileDelivery := artifact.NewLegacyDelivery(db, artifactSvc, previewSvc.OpenArtifactSource, sandboxops.NewFileDelivery(db))
	fileDelivery.CurrentTurn = func(runID, nodeID string) (artifact.Turn, error) {
		if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
			return soloSvc.CurrentArtifactTurn(runID, nodeID)
		}
		turn, err := eng.CurrentArtifactTurn(runID, nodeID)
		if row, ok := previewSvc.PreviewSandbox(runID, nodeID); ok {
			turn.SandboxID = row.ID
		}
		return turn, err
	}
	fileDelivery.Published = func(runID, nodeID string, turn artifact.Turn, file models.ArtifactAttachment) {
		if turn.SessionID != "" {
			soloSvc.ArtifactDelivered(runID, nodeID, turn, file)
		} else {
			eng.ArtifactDelivered(runID, nodeID, turn, file)
		}
	}
	host.SetArtifactFiles(mcp.NewArtifactFiles(artifact.DeliveryOf(fileDelivery), artifact.LegacyAttachment))

	frameAncestors, _ := cfg.Server.FrameAncestorOrigins()
	githubDevice := credential.NewGitHubDeviceFlow(credentialSvc, func() string { return config.GetConfig().GitHubOAuthClientID() })
	credentialSvc.SetGitHubLoginLookup(githubDevice.LookupLogin)
	onboardingModels := onboarding.NewModelSelection(modelConfigurationSvc, modelConnectionSvc.Resolve)
	authHTTP := authhttp.NewHTTP(authModule.Ports)
	authHTTP.Start()
	h := &handlers.Handlers{
		WF:              wfSvc,
		WorkflowEdit:    wfSvc,
		WorkflowHistory: wfSvc,
		Workspace:       reporting.NewWorkspaceView(workspaceSvc, workspaceWorkflows),
		Reporting:       reporting.New(db),
		Runs:            runSvc,
		Inbox:           inbox.New(runSvc, runSvc),
		VisitModels:     visitmodel.New(db),
		Arts:            artifactModule.API(),
		APIKeys:         identity.NewWorkflowAPIKeys(db, keyowner.New(db).Check),
		Agents:          agentSvc,
		AgentWorkspace:  agentSvc,
		SharedAgent:     sharedAgentSvc,
		Dash:            reporting.NewDashboard(db, true),
		Sbx:             sbxSvc,
		SandboxGuest:    resident.NewSandboxGuest(sbxSvc),
		Changes:         changesReader,
		Plugins:         plugins,
		Preview:         previewSvc,
		PreviewLanguage: func(solo bool, threadID, runID, nodeID string) lang.Tag {
			return sandboxops.PreviewAgentLanguage(db, solo, threadID, runID, nodeID)
		},
		Issues:              issueSvc,
		Notifications:       notificationSvc,
		Eng:                 eng,
		MCP:                 host,
		Solo:                soloSvc,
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
		GateShare:           gateShareLinks.Gate,
		ReviewShare:         gateShareLinks.Review,
		ShareApprovals:      gateShareLinks.Approval,
		AppPreviewShares:    gateShareLinks.AppPreviews,
		ShareInbox:          gateShareLinks.Inbox,
		GateShareNonces:     shareModule.Nonces(),
		GateShareTickets:    gateShareTickets,
		Embed:               embedStore,
		PageBridge:          pageHub,
		GateShareSessions:   gateShareSessions,
		GateShareLimiter:    gateshare.NewIPLimiter(),
		PublicAdvertise:     cfg.Server.PublicAdvertise,
		PreviewExpose:       previewExposePolicy,
		FrameAncestors:      frameAncestors,
		InjectBundles:       injectStore,
		Blobs:               blobStore,
		Onboarding:          onboarding.New(agentSvc, sharedAgentSvc, wfSvc, wfSvc, onboardingModels, projectSvc),
		Team:                onboarding.NewTeam(workspaceSvc, agentSvc, onboardingModels),
	}
	var maintenancePrepared atomic.Bool
	var maintenanceMu sync.Mutex
	h.Maintenance = func(ctx context.Context, begin bool) (map[string]any, error) {
		maintenanceMu.Lock()
		defer maintenanceMu.Unlock()
		if begin {
			coord.BeginDraining()
			eng.Halt()
		}
		state := map[string]any{"draining": coord.IsDraining(), "workflowDrivers": eng.ActiveDrivers(), "soloTurns": soloSvc.ActiveCount()}
		safe := coord.IsDraining() && eng.ActiveDrivers() == 0 && soloSvc.ActiveCount() == 0
		state["safeToStop"] = safe && maintenancePrepared.Load()
		if begin && safe {
			if err := sbxSvc.PrepareWorkspaceMaintenance(ctx); err != nil {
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
	sbxSvc.SetSSHAdminLookup(func(username string) bool {
		return authModule.Ports.Sessions.IsAdmin(db.Statement.Context, username)
	})
	sshGateway, sshGatewayInfo, err := startSSHGateway(cfg.SSHGateway, sshKeys, sbxSvc, workflowSSHAudit(sbxSvc.Get, runSvc.Get, auditSvc))
	if err != nil {
		log.Fatal().Err(err).Msg("ssh gateway")
	}
	h.SSHGateway = sshGatewayInfo
	h.Start()
	r := router.New(h, config.GetConfig)
	port := strconv.Itoa(cfg.Server.Port)
	addr := ":" + port
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal().Err(err).Str("addr", addr).Msg("listen failed")
	}
	if err := plugins.Start(context.Background()); err != nil {
		log.Fatal().Err(err).Msg("start feature plugins")
	}
	srv := &http.Server{Handler: r}
	// Agent MCP clients hold a tool-list SSE stream open for the whole run.
	srv.RegisterOnShutdown(host.CloseToolStreams)

	log.Info().Str("port", port).
		Str("config_path", cfgPath).Msg("approving server starting")

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server exited")
		}
	}()
	// Resume cold residents only after their bootstrap/MCP URLs are reachable.
	// Recovery must not delay workflow resume or shutdown signal handling.
	soloRecovery := soloflow.NewRecoveryProcess(sbxSvc, soloSvc.RestoreQueuedTurns)
	soloRecovery.Start(sweeperCtx)
	// Every provider hook is wired now; continue agent nodes whose sandboxes
	// survived the previous process.
	eng.ResumeInterrupted()
	// Put back dialogue turns that were still queued when it exited.
	eng.RestoreQueuedTurns()

	sig := <-quit
	log.Info().Str("signal", sig.String()).Msg("signal received")

	coord.BeginDraining()
	log.Info().Msg("drain started")

	// Stop admitting new work. Queued runs stay queued and running drivers
	// requeue at their next node boundary, so the next process picks both up.
	eng.Halt()

	// Sandboxes and ACP connections are left alone on purpose: closing an ACP
	// client makes the in-flight turn fail and discard its sandbox, while the
	// next process reattaches running agent sandboxes and resumes their nodes.
	stopSweeper()
	soloRecovery.Stop()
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

	// The Stop calls below only cancel loops and timers; none waits for node
	// goroutines. Exit without unwinding so those goroutines get no chance to
	// record failures for work the next process is about to resume.
	log.Info().Msg("exit")
	ledgerModule.Stop()
	h.Stop()
	authHTTP.Stop()
	wfSvc.Stop()
	notificationSvc.Stop()
	previewSvc.Stop()
	sandboxModule.Stop()
	soloSvc.Records.Stop()
	agentSvc.Stop()
	shareModule.Stop()
	host.Stop()
	if err := plugins.Stop(context.Background()); err != nil {
		log.Warn().Err(err).Msg("stop feature plugins")
	}
	eng.Stop()
	providerRegistry.Stop()
	modelConfigModule.Stop()
	projectSvc.Stop()
	credentialSvc.Stop()
	auditSvc.Stop()
	workspaceSvc.Stop()
	runSvc.Stop()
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

// logSandboxGatewayEnvironment reports the image the gateway owns, since it is
// no longer part of the Grasp configuration. Failure is informational only.
func waitSandboxGatewayReady(cfg *config.Config, gw *sandbox.GatewayClient) {
	if cfg.Sandbox.UsesGatewayTransport() {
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

func logSandboxGatewayEnvironment(gw *sandbox.GatewayClient) {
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
