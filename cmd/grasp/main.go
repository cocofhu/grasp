// Command grasp boots the Grasp backend: config, logging, database +
// seed, the grasp-tool MCP host, the session service
// engine, and the HTTP/WS API.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/conversationops"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/identity"
	"github.com/cocofhu/grasp/internal/logging"
	"github.com/cocofhu/grasp/internal/router"
	"github.com/cocofhu/grasp/internal/serverschema"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/storage/database"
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
	if err := runServer(process, cfg, cfgPath); err != nil {
		log.Fatal().Err(err).Msg("server stopped")
	}
}

func runServer(process context.Context, cfg *config.Config, cfgPath string) (result error) {
	process, stop := context.WithCancelCause(process)
	defer stop(nil)
	var inputs serviceInputs
	inputs.Storage.Schema = database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation)
	inputs.Storage.FreshDirs = []string{cfg.Engine.ProfilesRoot, agentcatalog.DefaultSharedAgentRoot(cfg.Engine.ProfilesRoot)}
	services, release, err := openServices(process, cfg, inputs)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release(context.WithoutCancel(process))) }()
	db := services.Storage.DB
	authModule := identity.NewAuth(db, config.GetConfig)
	authModule.Start()
	defer authModule.Stop()
	installationID, err := authModule.Ports.Installation.InstallationID(db.Statement.Context)
	if err != nil {
		return fmt.Errorf("load installation identity: %w", err)
	}
	if installationID == "" {
		return errors.New("missing installation identity")
	}
	sbxGateway, err := gateway.NewConfiguredGatewayClient(cfg.Sandbox)
	if err != nil {
		return fmt.Errorf("invalid sandbox gateway configuration: %w", err)
	}
	defer func() { _ = sbxGateway.Close() }()
	gatewayTimers := sbxGateway.ConnectionTimers()
	gatewayTimers.Start()
	defer gatewayTimers.Stop()
	port := strconv.Itoa(cfg.Server.Port)
	var app atomic.Pointer[http.Handler]
	srv, err := serveMachineLinks(cfg, sbxGateway, &app, port, stop)
	if err != nil {
		return err
	}
	defer func() { _ = srv.Close() }()
	err = waitSandboxGatewayReady(process, cfg, sbxGateway)
	if process.Err() != nil {
		log.Info().Msg("shutdown during runner discovery")
		return serverCause(process)
	}
	if err != nil {
		return fmt.Errorf("runner unavailable before startup reconciliation: %w", err)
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

	defer configWatcher.Stop()
	gin.SetMode(gin.ReleaseMode)

	core, err := startInstallationServices(cfg, db, services.Storage.Blobs)
	if err != nil {
		return err
	}
	defer core.close()
	sweeperCtx, stopSweeper := context.WithCancel(context.Background())
	defer stopSweeper()
	project, err := startProjectServices(sweeperCtx, cfg, db, core, sbxGateway, installationID)
	if err != nil {
		return err
	}
	defer project.close()
	coord := shutdown.New(shutdownHTTPTimeout)
	h, authHTTP := newHTTPHandlers(cfg, db, authModule, core, project, coord)
	defer authHTTP.Stop()
	sshKeys := identity.NewSSHKeys(db, config.GetConfig)
	h.SSHKeys = sshKeys
	sshGateway, sshGatewayInfo, err := startSSHGateway(cfg.SSHGateway, sshKeys, project.sandboxes, projectSSHAudit(project.sandboxes.Get, core.audit))
	if err != nil {
		return fmt.Errorf("ssh gateway: %w", err)
	}
	if sshGateway != nil {
		defer func() { _ = sshGateway.Stop() }()
	}
	h.SSHGateway = sshGatewayInfo
	h.Start()
	defer h.Stop()
	r := router.New(h, config.GetConfig)
	stopBackground, err := startBackground(sweeperCtx, core, project)
	if err != nil {
		return fmt.Errorf("start background services: %w", err)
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
	drain, cancelDrain := context.WithTimeout(context.Background(), shutdownHTTPTimeout)
	if err := conversationRecovery.Close(drain); err != nil {
		log.Warn().Err(err).Msg("drain conversation recovery")
	}
	if err := stopBackground(drain); err != nil {
		log.Warn().Err(err).Msg("drain background services")
	}
	cancelDrain()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownHTTPTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn().Err(err).Msg("http server shutdown")
	}

	return serverCause(process)
}

func serverCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, context.Canceled) {
		return nil
	}
	return cause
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

func serveMachineLinks(cfg *config.Config, sbxGateway *gateway.GatewayClient, app *atomic.Pointer[http.Handler], port string, stop context.CancelCauseFunc) (*http.Server, error) {
	srv := &http.Server{Handler: sbxGateway.WithMachineLinks(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if h := app.Load(); h != nil {
			(*h).ServeHTTP(w, req)
			return
		}
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))}
	if err := sbxGateway.ServeMachineTLS(srv, cfg.Server); err != nil {
		return nil, fmt.Errorf("start machine link HTTPS: %w", err)
	}
	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		_ = srv.Close()
		return nil, fmt.Errorf("listen on %s: %w", port, err)
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			stop(fmt.Errorf("server exited: %w", err))
		}
	}()
	return srv, nil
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
