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

// Listener diagnostics are fixed migration hints. Keep addresses, connection
// strings and keys out of the reason reported to the operator.
type controlListenerError struct{ reason string }

func (e *controlListenerError) Error() string { return e.reason }

// A Docker daemon only knows its own containers. A second daemon could
// acknowledge deletion of a workload still running on the first host.
func validateControlListener(backend, addr, redisURL, key string) *controlListenerError {
	if redisURL == "" {
		return &controlListenerError{reason: "SBGW_REDIS_URL is required for Runner routes"}
	}
	host, port, err := net.SplitHostPort(addr)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 {
		return &controlListenerError{reason: "SBGW_CONTROL_ADDR requires a private HTTP listener with a nonzero port"}
	}
	if backend == "docker" {
		if os.Getenv("SBGW_REPLICA_ID") != "" || os.Getenv("SBGW_REPLICA_ORIGINS") != "" {
			return &controlListenerError{reason: "replica settings are unavailable for Docker"}
		}
		local, err := netip.ParseAddr(host)
		if key != "" {
			return &controlListenerError{reason: "unused SBGW_STATE_KEY for Docker"}
		}
		if err != nil || !local.IsLoopback() {
			return &controlListenerError{reason: "use one Docker Gateway per database with loopback-only control"}
		}
	}
	return nil
}

func main() {
	logging.Init("sandbox-gateway")

	configPath := flag.String("config", envOr("SBGW_CONFIG", defaultConfigPath(imageConfigPath)), "path to config YAML")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal().Err(err).Str("config_path", *configPath).Msg("load config failed")
	}
	addr := os.Getenv("SBGW_CONTROL_ADDR")
	if err := validateControlListener(cfg.Driver, addr, os.Getenv("SBGW_REDIS_URL"), os.Getenv("SBGW_STATE_KEY")); err != nil {
		log.Fatal().Err(err).Str("reason", err.reason).Msg("invalid gateway control listener")
	}
	if *configPath == "" {
		log.Warn().Str("driver", cfg.Driver).Msg("no config file; using built-in backend defaults and SBGW_* environment")
	}
	pool, err := poolConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid Gateway configuration")
	}
	log.Info().
		Str("driver", cfg.Driver).
		Str("db_driver", cfg.Database.Driver).
		Str("db_host", cfg.Database.Host).
		Str("db_name", cfg.Database.Name).
		Bool("db_dsn_set", cfg.Database.DSN != "").
		Str("image", cfg.DefaultImage()).
		Msg("Gateway starting")

	ctx, stop := gatewayLifetime(func(sig os.Signal) {
		log.Debug().Str("signal", sig.String()).Msg("gateway shutdown signal received")
	})
	defer stop()
	if err := runGateway(ctx, cfg, pool, addr); err != nil {
		if errors.Is(err, database.ErrNonEmpty) {
			log.Fatal().Msg("an empty sandbox-gateway database is required")
		}
		log.Fatal().Err(err).Msg("gateway failed")
	}
}

// Keep receiving both signals until shutdown completes. Cancellation is
// idempotent, but each delivery is reported after admission has stopped.
func gatewayLifetime(received func(os.Signal)) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sig := range signals {
			cancel()
			received(sig)
		}
	}()
	return ctx, sync.OnceFunc(func() {
		signal.Stop(signals)
		close(signals)
		<-done
		cancel()
	})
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
	} else {
		st.Routes, err = cluster.OpenRoutes(parent, installationID, os.Getenv("SBGW_REDIS_URL"))
		if err != nil {
			return fmt.Errorf("open Runner routes: %w", err)
		}
		defer st.Routes.Close()
	}
	if err := st.RunnerRoutes().ConfigureReplicas(os.Getenv("SBGW_REPLICA_ID"), os.Getenv("SBGW_REPLICA_ORIGINS")); err != nil {
		return err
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
	err = servePool(ctx, addr, guestAddr, controlHandler(ctx, svc.Ready, router), http.HandlerFunc(svc.BootstrapHandler), http.HandlerFunc(svc.RegisterRunner))
	stop()
	background.Wait()
	drain, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if e := svc.Drain(drain); e != nil {
		log.Warn().Err(e).Msg("gateway drained with unfinished provisioning")
	}
	return err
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
