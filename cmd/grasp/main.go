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

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/logging"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

const (
	initCommand          = "init"
	setupCommand         = "setup-code"
	rotateCommand        = "rotate-secrets"
	upgradeCommand       = "upgrade-projects"
	onlineUpgradeCommand = "upgrade-online"

	// shutdownHTTPTimeout bounds how long shutdown waits for in-flight HTTP
	// requests. It is also the grace shown on the draining banner.
	shutdownHTTPTimeout = 10 * time.Second
)

func main() {
	serverLog := logging.Setup()
	// A signal during gateway discovery must interrupt the wait before any
	// reconciliation starts. Later signals take the normal drain path.
	process, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stopSignals()

	cfg, cfgPath, action := loadServerConfig(os.Args[1:])
	if cfg.Server.Cluster && action != initCommand && cfg.Database.TenantID == "" {
		log.Fatal().Msg("set GRASP_TENANT_ID to the identifier returned by grasp init")
	}
	switch action {
	case initCommand:
		id, err := initialize(process, cfg)
		if err != nil {
			log.Fatal().Err(err).Msg("initialize installation")
		}
		if _, err := fmt.Println(id); err != nil {
			log.Fatal().Err(err).Msg("print installation id")
		}
		return
	case onlineUpgradeCommand:
		if err := serverschema.UpgradeOnline(process, cfg.Database); err != nil {
			log.Fatal().Err(err).Msg("upgrade PostgreSQL schema online")
		}
		return
	case upgradeCommand:
		if err := serverschema.New().UpgradeAdditive(cfg.Database, serverschema.ProjectUpgradeSources()); err != nil {
			log.Fatal().Err(err).Msg("upgrade project schema")
		}
		return
	case rotateCommand:
		if err := rotateSecrets(process, cfg); err != nil {
			log.Fatal().Err(err).Msg("rotate credential key")
		}
		log.Info().Msg("credential key rotated")
		return
	case setupCommand:
		if err := printSetupCode(cfg); err != nil {
			log.Fatal().Err(err).Msg("issue installation code")
		}
		return
	}
	// CLI commands above reserve stdout for machine-readable results.
	log.Logger = serverLog
	if err := runServer(process, cfg, cfgPath); err != nil {
		log.Fatal().Err(err).Msg("server stopped")
	}
	log.Info().Msg("exit")
}

// initialize prepares the same installation as server startup without
// exposing listeners or requiring the gateway to be online.
func initialize(ctx context.Context, cfg *config.Config) (string, error) {
	core, release, err := assemble(ctx, cfg)
	if err != nil {
		return "", err
	}
	id := core.Identity.Service.TenantID()
	if err := release(context.WithoutCancel(ctx)); err != nil {
		return "", err
	}
	return id, nil
}

func assemble(ctx context.Context, cfg *config.Config) (services, lifecycle.Stop, error) {
	if cfg.SecretsKey() == "" {
		return services{}, nil, errors.New("security.secrets_key is required")
	}
	configureKeySource(cfg)
	var in serviceInputs
	in.Storage.Schema = serverschema.New()
	return openServices(ctx, cfg, in)
}

func runServer(process context.Context, cfg *config.Config, cfgPath string) (result error) {
	switch os.Getenv("GRASP_ROLLOUT_SOURCE_TABLES") {
	case "", "46", "55":
	default:
		return errors.New("invalid GRASP_ROLLOUT_SOURCE_TABLES")
	}
	process, stop := context.WithCancelCause(process)
	defer stop(nil)
	services, release, err := assemble(process, cfg)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, release(context.WithoutCancel(process))) }()
	sbxGateway, err := gateway.NewConfiguredGatewayClient(cfg.Sandbox)
	if err != nil {
		return fmt.Errorf("invalid sandbox gateway configuration: %w", err)
	}
	defer func() { _ = sbxGateway.Close() }()
	gatewayTimers := sbxGateway.ConnectionTimers()
	gatewayTimers.Start()
	defer gatewayTimers.Stop()
	port := strconv.Itoa(cfg.Server.Port)
	node := serverNode{gateway: sbxGateway, services: services}
	srv, err := servePublic(&node.app, port, stop)
	if err != nil {
		return err
	}
	defer func() { _ = srv.Close() }()
	err = waitSandboxGatewayReady(process, cfg, sbxGateway)
	if process.Err() != nil {
		log.Info().Msg("shutdown during gateway discovery")
		return serverCause(process)
	}
	if err != nil {
		return fmt.Errorf("gateway unavailable before startup reconciliation: %w", err)
	}
	go logSandboxGatewayEnvironment(process, sbxGateway)

	return node.serve(process, cfg, cfgPath, srv)
}

type serverNode struct {
	services
	gateway *gateway.GatewayClient
	app     atomic.Pointer[http.Handler]
}

func (node *serverNode) serve(process context.Context, cfg *config.Config, cfgPath string, srv *http.Server) (result error) {
	if process.Err() != nil {
		return serverCause(process)
	}
	// Reload on ConfigMap writes. Values captured below at boot
	// (port, db, provider options) need a restart; the watcher logs a warning
	// when those change so ops know to roll the pod.
	var configWatcher config.Watcher
	if err := configWatcher.Start(process, cfgPath); err != nil {
		log.Warn().Err(err).Msg("config watcher failed to start (hot-reload disabled)")
	}

	defer configWatcher.Stop()
	gin.SetMode(gin.ReleaseMode)

	core, err := startInstallationServices(process, cfg, node.services)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, core.close(context.WithoutCancel(process))) }()
	// Follow process cancellation while starting workers. Once the router is
	// published, only the drain sequence below may cancel them.
	sweeperCtx, stopSweeper := context.WithCancel(context.WithoutCancel(process))
	defer stopSweeper()
	detach := context.AfterFunc(process, stopSweeper)
	defer detach()
	project, err := startProjectServices(process, sweeperCtx, core, node.gateway, node.Identity.Service.TenantID())
	if err != nil {
		if err == process.Err() {
			return serverCause(process)
		}
		return err
	}
	defer project.close()
	if process.Err() != nil {
		return serverCause(process)
	}
	coord := lifecycle.NewCoordinator(shutdownHTTPTimeout)
	r, err := core.Http.Router(project.httpRuntime(cfg, coord, node.Identity.Service.SSHKeys))
	if err != nil {
		return fmt.Errorf("bind HTTP runtime: %w", err)
	}
	if process.Err() != nil {
		return serverCause(process)
	}
	// Reserve the independent listener before publishing either router.
	ln, err := net.Listen("tcp", cfg.Server.MCPListen)
	if err != nil {
		return fmt.Errorf("listen on server.mcp_listen: %w", err)
	}
	defer func() { _ = ln.Close() }()
	stopBackground, err := startBackground(sweeperCtx, project)
	if err != nil {
		return fmt.Errorf("start background services: %w", err)
	}
	var public http.Handler = r
	// Agent MCP clients hold a tool-list SSE stream open for the whole run.
	srv.RegisterOnShutdown(core.Mcp.Host.CloseToolStreams)

	// A canceled startup must roll back the acquired workers without
	// exposing a router or starting conversation recovery.
	if !detach() || process.Err() != nil {
		stopSweeper()
		rollback, cancel := context.WithTimeout(context.WithoutCancel(process), shutdownHTTPTimeout)
		defer cancel()
		return errors.Join(serverCause(process), stopBackground(rollback))
	}
	process, stop := context.WithCancelCause(process)
	defer stop(nil)
	runner := core.serveRunner(ln, stop)
	defer func() { _ = runner.Close() }()
	node.app.Store(&public)
	log.Info().Int("port", cfg.Server.Port).
		Str("config_path", cfgPath).Msg("grasp server starting")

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
	shutdownListeners(srv, runner)
	return serverCause(process)
}

func shutdownListeners(public, runner *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownHTTPTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runner.Shutdown(ctx) }()
	if err := public.Shutdown(ctx); err != nil {
		log.Warn().Err(err).Msg("http server shutdown")
	}
	if err := <-done; err != nil {
		log.Warn().Err(err).Msg("Runner listener shutdown")
	}
}

// serveRunner shares the installation and shutdown cause with the public
// listener, but receives only the dedicated allowlisted router.
func (core *installationServices) serveRunner(ln net.Listener, stop context.CancelCauseFunc) *http.Server {
	srv := &http.Server{
		Handler:           core.Http.Routes.Runner(core.Http.Handlers),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			stop(fmt.Errorf("runner listener exited: %w", err))
		}
	}()
	return srv
}

func serverCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, context.Canceled) {
		return nil
	}
	return cause
}

func configureKeySource(cfg *config.Config) {
	// The server must never start writing with a different key on config reload.
	key := cfg.SecretsKey()
	crypto.SetKeySource(func() string { return key })
}

func publicHandler(app *atomic.Pointer[http.Handler]) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if h := app.Load(); h != nil {
			(*h).ServeHTTP(w, req)
			return
		}
		http.Error(w, "starting", http.StatusServiceUnavailable)
	})
}

func servePublic(app *atomic.Pointer[http.Handler], port string, stop context.CancelCauseFunc) (*http.Server, error) {
	srv := &http.Server{Handler: publicHandler(app)}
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

func serverCommand(args []string) (action, cfgPath string) {
	// Config: single YAML file (CONFIG_PATH, default "config.yaml"); on K8s
	// it is typically mounted from a ConfigMap at deploy time.
	cfgPath = os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}
	if len(args) > 0 {
		switch args[0] {
		case upgradeCommand, onlineUpgradeCommand, setupCommand, rotateCommand, initCommand:
			action, args = args[0], args[1:]
		}
	}
	if len(args) > 0 {
		cfgPath = args[0]
	}
	return action, cfgPath
}

func loadServerConfig(args []string) (*config.Config, string, string) {
	action, cfgPath := serverCommand(args)
	if err := config.Load(cfgPath); err != nil {
		log.Fatal().Err(err).Str("path", cfgPath).Msg("load config failed")
	}
	return config.GetConfig(), cfgPath, action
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
func startBackground(ctx context.Context, project *projectServices) (lifecycle.Stop, error) {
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
	return lifecycle.Start(ctx, steps...)
}
