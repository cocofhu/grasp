// Command server boots the Grasp backend: config, logging, database +
// seed, the grasp-tool MCP host, the session service
// engine, and the HTTP/WS API.
package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/identity"
	"github.com/cocofhu/grasp/internal/logging"
	"github.com/cocofhu/grasp/internal/router"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/kernel/lifecycle"
)

const (
	// shutdownHTTPTimeout bounds how long shutdown waits for in-flight HTTP
	// requests. It is also the grace shown on the draining banner.
	shutdownHTTPTimeout = 10 * time.Second
)

func main() {
	logging.Setup()
	// A signal during runner discovery must interrupt the wait before any
	// reconciliation starts. Later signals take the normal drain path.
	process, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stopSignals()

	cfg, cfgPath, setupCode := loadServerConfig(os.Args[1:])
	if setupCode {
		if err := printSetupCode(cfg); err != nil {
			log.Fatal().Err(err).Msg("issue installation code")
		}
		return
	}
	runServer(process, cfg, cfgPath)
}

func runServer(process context.Context, cfg *config.Config, cfgPath string) {
	db := openServerDatabase(cfg)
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
	srv := serveMachineLinks(cfg, sbxGateway, &app, port)
	err = waitSandboxGatewayReady(process, cfg, sbxGateway)
	if process.Err() != nil {
		_ = srv.Close()
		gatewayTimers.Stop()
		authModule.Stop()
		log.Info().Msg("shutdown during runner discovery")
		return
	}
	if err != nil {
		log.Fatal().Err(err).Msg("runner unavailable before startup reconciliation")
	}
	go logSandboxGatewayEnvironment(process, sbxGateway)

	configureKeySource(cfg)

	// Reload on ConfigMap writes. Values captured below at boot
	// (port, db, provider options) need a restart; the watcher logs a warning
	// when those change so ops know to roll the pod.
	var configWatcher config.Watcher
	if err := configWatcher.Start(context.Background(), cfgPath); err != nil {
		log.Warn().Err(err).Msg("config watcher failed to start (hot-reload disabled)")
	}

	gin.SetMode(gin.ReleaseMode)

	core := startInstallationServices(cfg, db)
	sweeperCtx, stopSweeper := context.WithCancel(context.Background())
	project := startProjectServices(sweeperCtx, cfg, db, core, sbxGateway, installationID)
	coord := shutdown.New(shutdownHTTPTimeout)
	h, authHTTP := newHTTPHandlers(cfg, db, authModule, core, project, coord)
	sshKeys := identity.NewSSHKeys(db, config.GetConfig)
	h.SSHKeys = sshKeys
	sshGateway, sshGatewayInfo, err := startSSHGateway(cfg.SSHGateway, sshKeys, project.sandboxes, projectSSHAudit(project.sandboxes.Get, core.audit))
	if err != nil {
		log.Fatal().Err(err).Msg("ssh gateway")
	}
	h.SSHGateway = sshGatewayInfo
	h.Start()
	r := router.New(h, config.GetConfig)
	stopBackground, err := startBackground(sweeperCtx, core, project)
	if err != nil {
		log.Fatal().Err(err).Msg("start background services")
	}
	var public http.Handler = r
	// Agent MCP clients hold a tool-list SSE stream open for the whole run.
	srv.RegisterOnShutdown(core.host.CloseToolStreams)

	log.Info().Str("port", port).
		Str("config_path", cfgPath).Msg("grasp server starting")

	app.Store(&public)

	// Resume cold residents only after their bootstrap/MCP URLs are reachable.
	// Retry pending chat releases after restart and on each recovery sweep.
	conversationRecovery := conversationops.NewRecoveryProcess(project.sandboxes, func() {
		project.sessions.RecoverSessions(sweeperCtx)
	})
	conversationRecovery.Start(sweeperCtx)

	<-process.Done()
	log.Info().Str("signal", context.Cause(process).Error()).Msg("signal received")

	coord.BeginDraining()
	log.Info().Msg("drain started")

	// Sandboxes and ACP connections are left alone on purpose: closing an ACP
	// client makes the in-flight turn fail and discard its sandbox, while the
	// next process recovers session receipts and resumes pending turns.
	stopSweeper()
	project.sessions.StopQueueEdits()
	core.loginManager.Stop()
	drain, cancelDrain := context.WithTimeout(context.Background(), shutdownHTTPTimeout)
	if err := conversationRecovery.Close(drain); err != nil {
		log.Warn().Err(err).Msg("drain conversation recovery")
	}
	if err := stopBackground(drain); err != nil {
		log.Warn().Err(err).Msg("drain background services")
	}
	cancelDrain()
	project.browser.Stop()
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
	project.service.Stop()

	log.Info().Msg("exit")
	stopServices(core, project, h, authHTTP)
	configWatcher.Stop()
	gatewayTimers.Stop()
	authModule.Stop()
	os.Exit(0)
}

func configureKeySource(cfg *config.Config) {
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
}

func serveMachineLinks(cfg *config.Config, sbxGateway *gateway.GatewayClient, app *atomic.Pointer[http.Handler], port string) *http.Server {
	srv := &http.Server{Handler: sbxGateway.WithMachineLinks(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if h := app.Load(); h != nil {
			(*h).ServeHTTP(w, req)
			return
		}
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))}
	if err := sbxGateway.ServeMachineTLS(srv, cfg.Server); err != nil {
		log.Fatal().Err(err).Msg("start machine link HTTPS")
	}
	serveHTTP(srv, port)
	return srv
}

func openServerDatabase(cfg *config.Config) *gorm.DB {
	freshDirs := []string{cfg.Storage.BlobsRoot, cfg.Engine.ProfilesRoot, agentcatalog.DefaultSharedAgentRoot(cfg.Engine.ProfilesRoot)}
	if !cfg.SandboxBackup.S3.Enabled() {
		freshDirs = append(freshDirs, cfg.SandboxBackup.LocalDir)
	}
	db, err := database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation).OpenWithFiles(cfg.Database, filepath.Join(cfg.Storage.BlobsRoot, "payloads"), freshDirs...)
	if err != nil {
		log.Fatal().Err(err).Msg("open database failed")
	}
	return db
}

func loadServerConfig(args []string) (*config.Config, string, bool) {
	// Config: single YAML file (CONFIG_PATH, default "config.yaml"); on K8s
	// it is typically mounted from a ConfigMap at deploy time.
	cfgPath := os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}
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
	return config.GetConfig(), cfgPath, setupCode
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

func waitSandboxGatewayReady(parent context.Context, cfg *config.Config, gw *gateway.GatewayClient) error {
	ctx, cancel := context.WithTimeout(parent, cfg.SandboxCreateTimeout())
	defer cancel()
	return gw.WaitTransportReady(ctx)
}

// logSandboxGatewayEnvironment reports the image the gateway owns, since it is
// no longer part of the Grasp configuration. Failure is informational only.
func logSandboxGatewayEnvironment(parent context.Context, gw *gateway.GatewayClient) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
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

// startBackground starts only the services selected for this process.
// Acquisition and cleanup share one entry so they cannot drift apart.
func startBackground(ctx context.Context, core *installationServices, project *projectServices) (lifecycle.Stop, error) {
	steps := []lifecycle.Step{
		{Name: "features", Start: func(ctx context.Context) (lifecycle.Stop, error) {
			if err := project.plugins.Start(ctx); err != nil {
				return nil, err
			}
			return project.plugins.Stop, nil
		}},
		{Name: "sandbox", Start: func(ctx context.Context) (lifecycle.Stop, error) {
			project.sweeper.Start(ctx)
			return project.sweeper.Close, nil
		}},
	}
	if core.changes != nil {
		steps = append(steps, lifecycle.Step{Name: "workspace-changes", Start: func(ctx context.Context) (lifecycle.Stop, error) {
			core.changes.Start(ctx)
			return core.changes.Close, nil
		}})
	}
	return lifecycle.Start(ctx, steps...)
}
