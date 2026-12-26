package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"sandbox-gateway/internal/api"
	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/driver"
	dockerdriver "sandbox-gateway/internal/driver/docker"
	e2bdriver "sandbox-gateway/internal/driver/e2b"
	k8sdriver "sandbox-gateway/internal/driver/kubernetes"
	"sandbox-gateway/internal/logging"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"github.com/rs/zerolog/log"
)

// A Docker daemon only knows its own containers. A second daemon could
// acknowledge deletion of a workload still running on the first host.
func validateControlListener(backend, addr, redisURL, key string) error {
	if key != "" && redisURL == "" {
		return errors.New("SBGW_STATE_KEY requires SBGW_REDIS_URL")
	}
	host, port, err := net.SplitHostPort(addr)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 {
		return errors.New("SBGW_CONTROL_ADDR requires a private HTTP listener with a nonzero port")
	}
	if backend == "docker" {
		local, err := netip.ParseAddr(host)
		if redisURL != "" || err != nil || !local.IsLoopback() {
			return errors.New("Docker requires one Runner per database with loopback-only control and no shared state")
		}
	}
	return nil
}

func main() {
	logging.Init("sandbox-gateway")

	configPath := flag.String("config", envOr("SBGW_CONFIG", defaultConfigPath(imageConfigPath)), "path to config YAML")
	healthcheck := flag.Bool("healthcheck", false, "check Runner readiness without initializing its driver")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal().Err(err).Str("config_path", *configPath).Msg("load config failed")
	}
	addr := os.Getenv("SBGW_CONTROL_ADDR")
	if err := validateControlListener(cfg.Driver, addr, os.Getenv("SBGW_REDIS_URL"), os.Getenv("SBGW_STATE_KEY")); err != nil {
		log.Fatal().Err(err).Msg("invalid gateway control listener")
	}
	if *configPath == "" && !*healthcheck {
		log.Warn().Str("driver", cfg.Driver).Msg("no config file; using built-in backend defaults and SBGW_* environment")
	}
	pool, err := runnerConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid runner configuration")
	}
	if *healthcheck {
		if err := probeControl(addr); err != nil {
			log.Fatal().Err(err).Msg("runner healthcheck failed")
		}
		return
	}
	log.Info().
		Str("driver", cfg.Driver).
		Str("db_driver", cfg.Database.Driver).
		Str("db_host", cfg.Database.Host).
		Str("db_name", cfg.Database.Name).
		Bool("db_dsn_set", cfg.Database.DSN != "").
		Str("image", cfg.DefaultImage()).
		Msg("runner starting")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := runGateway(ctx, cfg, pool, addr); err != nil {
		log.Fatal().Err(err).Msg("gateway failed")
	}
}

func runGateway(parent context.Context, cfg *config.Config, pool service.Pool, addr string) error {
	delivery, err := service.NewDelivery(os.Getenv("SBGW_BOOTSTRAP_URL"), os.Getenv("SBGW_BOOTSTRAP_SOURCE"))
	if err != nil {
		return fmt.Errorf("SBGW_BOOTSTRAP_URL and SBGW_BOOTSTRAP_SOURCE: %w", err)
	}
	guestAddr := os.Getenv("SBGW_BOOTSTRAP_ADDR")
	if guestAddr == "" {
		return errors.New("SBGW_BOOTSTRAP_ADDR is required")
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	pg, err := db.DB()
	if err != nil {
		return err
	}
	defer func() { _ = pg.Close() }()
	installationID, err := database.InstallationID(db)
	if err != nil {
		return fmt.Errorf("load Gateway installation identity: %w", err)
	}
	st := store.New(db)
	var coord *cluster.Cluster
	if cfg.Driver != "docker" {
		coord, err = cluster.Open(pg, installationID, os.Getenv("SBGW_REDIS_URL"), os.Getenv("SBGW_STATE_KEY"))
		if err != nil {
			return fmt.Errorf("shared gateway state: %w", err)
		}
		defer coord.Close()
		st.C = coord
	}
	if err := st.Prepare(parent); err != nil {
		return err
	}
	drv, err := buildDriver(cfg, installationID, coord)
	if err != nil {
		return fmt.Errorf("build driver failed: %w", err)
	}
	if closer, ok := drv.(io.Closer); ok {
		defer func() {
			if err := closer.Close(); err != nil {
				log.Error().Err(err).Msg("close gateway driver")
			}
		}()
	}
	pool.Target = driver.TargetOf(drv)
	if err := pool.ValidateStore(parent, st); err != nil {
		return fmt.Errorf("pool does not own this database: %w", err)
	}
	if shared, ok := drv.(*e2bdriver.Shared); ok {
		shared.StartMaintenance()
	}
	svc := service.New(drv, st, service.Config{
		Delivery:         delivery,
		Pool:             pool,
		Image:            cfg.DefaultImage(),
		FinalizeTimeout:  cfg.FinalizeTimeout(),
		Resources:        cfg.ResourcePolicy(),
		OrphanGCInterval: cfg.OrphanGCInterval(),
		OrphanGCMinAge:   cfg.OrphanGCMinAge(),
	})

	ctx, stop := context.WithCancel(parent)
	defer stop()
	var background sync.WaitGroup
	background.Go(func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		run := svc.ReconcileOnStartup
		for {
			scan, cancel := context.WithTimeout(ctx, 2*time.Minute)
			coord.Periodic(scan, "reconcile", 50*time.Second, run)
			cancel()
			if coord == nil {
				run = svc.RetryReinstallProbes
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
	if cfg.OrphanGC.Enabled {
		background.Go(func() { svc.RunOrphanGC(ctx) })
	}
	router := api.NewControlRouter(api.NewHandler(svc), cfg)
	err = servePool(ctx, addr, guestAddr, controlHandler(ctx, svc.Ready, router), http.HandlerFunc(svc.BootstrapHandler))
	stop()
	background.Wait()
	drain, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if e := svc.Drain(drain); e != nil {
		log.Warn().Err(e).Msg("gateway drained with unfinished provisioning")
	}
	return err
}

func servePool(ctx context.Context, controlAddr, guestAddr string, control, download http.Handler) error {
	listener, err := net.Listen("tcp", controlAddr)
	if err != nil {
		return err
	}
	guest, err := net.Listen("tcp", guestAddr)
	if err != nil {
		_ = listener.Close()
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- serveControl(ctx, listener, control) }()
	go func() { done <- serveControl(ctx, guest, download) }()
	first := <-done
	cancel()
	return errors.Join(first, <-done)
}

func controlHandler(lifetime context.Context, ready func(context.Context) error, router http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /healthz also identifies the recovery driver to Grasp Server.
		if r.URL.Path == "/readyz" {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if lifetime.Err() != nil || ready(ctx) != nil {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		router.ServeHTTP(w, r)
	})
}

func serveControl(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(drain); err != nil {
		_ = server.Close()
		return err
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func buildDriver(cfg *config.Config, installationID string, coord *cluster.Cluster) (driver.Driver, error) {
	prefix := "gw-" + installationID + "-"
	switch cfg.Driver {
	case "docker":
		return dockerdriver.New(dockerdriver.Options{
			Network:    cfg.Docker.Network,
			NamePrefix: prefix,
			ShmSize:    cfg.Docker.ShmSize,
		}), nil
	case "kubernetes":
		return k8sdriver.New(k8sdriver.Options{
			InCluster:          cfg.Kubernetes.InCluster,
			Kubeconfig:         cfg.Kubernetes.Kubeconfig,
			Namespace:          cfg.Kubernetes.Namespace,
			NamePrefix:         prefix,
			InstallationID:     installationID,
			StorageClass:       cfg.Kubernetes.StorageClass,
			DataDiskGi:         cfg.Kubernetes.Resources.Default.DiskGi,
			PVCAnnotations:     cfg.Kubernetes.PVCAnnotations,
			ImagePullSecret:    cfg.Kubernetes.ImagePullSecret,
			ImagePullPolicy:    cfg.Kubernetes.ImagePullPolicy,
			CPUCores:           cfg.Kubernetes.Resources.Default.CPUCores,
			MemoryMB:           cfg.Kubernetes.Resources.Default.MemoryMB,
			CPURequestCores:    cfg.Kubernetes.CPURequestCores,
			MemoryRequestMB:    cfg.Kubernetes.MemoryRequestMB,
			CPURequestRatio:    cfg.Kubernetes.CPURequestRatio,
			MemoryRequestRatio: cfg.Kubernetes.MemoryRequestRatio,
		})
	case "e2b":
		profiles := make([]e2bdriver.TemplateProfile, 0, len(cfg.E2B.Templates))
		for _, name := range cfg.TemplateNames() {
			template := cfg.E2B.Templates[name]
			profiles = append(profiles, e2bdriver.TemplateProfile{
				Image: name, TemplateID: template.TemplateID,
				CPUCores: template.CPUCores, MemoryMB: template.MemoryMB, DiskGi: template.DiskGi,
			})
		}
		return e2bdriver.NewUnstarted(e2bdriver.Options{
			ClientOptions: e2bdriver.ClientOptions{
				APIURL: cfg.E2B.APIURL, SandboxURL: cfg.E2B.SandboxURL,
				APIKey: cfg.E2B.APIKey, Dialect: cfg.E2B.Dialect,
			},
			OwnerID: installationID, Cluster: coord, Profiles: profiles,
			BootTimeout:   time.Duration(cfg.E2B.BootTimeoutSeconds) * time.Second,
			Lease:         time.Duration(cfg.E2B.LeaseSeconds) * time.Second,
			RenewInterval: time.Duration(cfg.E2B.RenewIntervalSeconds) * time.Second,
			AutoPause:     cfg.E2B.AutoPause,
		})
	default:
		return nil, fmt.Errorf("unknown driver %q", cfg.Driver)
	}
}

// imageConfigPath is where the published image and examples mount the YAML.
const imageConfigPath = "/etc/sandbox-gateway/config.yaml"

// defaultConfigPath loads the conventional mount without requiring
// SBGW_CONFIG; env-only deployments without that file keep built-in defaults.
func defaultConfigPath(path string) string {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return path
	}
	return ""
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
