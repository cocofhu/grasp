package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sandbox-gateway/internal/cluster"
	"time"

	"sandbox-gateway/internal/api"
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
func validateControlMode(backend, addr, redisURL string) error {
	if backend == "docker" && (addr != "" || redisURL != "") {
		return fmt.Errorf("Docker requires a single outbound Runner per database; shared control supports Kubernetes and E2B")
	}
	return nil
}

func main() {
	logging.Init("sandbox-gateway")

	configPath := flag.String("config", envOr("SBGW_CONFIG", defaultConfigPath(imageConfigPath)), "path to config YAML")
	healthcheck := flag.Bool("healthcheck", false, "check the active Runner link and exit without initializing its driver")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal().Err(err).Str("config_path", *configPath).Msg("load config failed")
	}
	addr := os.Getenv("SBGW_CONTROL_ADDR")
	if err := validateControlMode(cfg.Driver, addr, os.Getenv("SBGW_REDIS_URL")); err != nil {
		log.Fatal().Err(err).Msg("invalid gateway control mode")
	}
	if *configPath == "" && !*healthcheck {
		log.Warn().Str("driver", cfg.Driver).Msg("no config file; using built-in backend defaults and SBGW_* environment")
	}
	pool, err := runnerConfig(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid runner configuration")
	}
	if *healthcheck {
		if err := probeRunner(pool.ID); err != nil {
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

	db, err := database.Open(cfg.Database)
	if err != nil {
		log.Fatal().Err(err).Str("db_driver", cfg.Database.Driver).Msg("open database failed")
	}
	installationID, err := database.InstallationID(db)
	if err != nil {
		log.Fatal().Err(err).Msg("load Gateway installation identity")
	}
	st := store.New(db)
	var coord *cluster.Cluster
	if addr != "" || cfg.Driver == "e2b" || os.Getenv("SBGW_REDIS_URL") != "" {
		pg, e := db.DB()
		if e != nil {
			log.Fatal().Err(e).Msg("database pool")
		}
		coord, e = cluster.Open(pg, installationID, os.Getenv("SBGW_REDIS_URL"), os.Getenv("SBGW_STATE_KEY"))
		if e != nil {
			log.Fatal().Err(e).Msg("shared gateway state")
		}
		defer coord.Close()
		st.C = coord
	}
	if err := pool.ValidateStore(context.Background(), st); err != nil {
		log.Fatal().Err(err).Msg("pool does not own this database")
	}
	drv, err := buildDriver(cfg, installationID, coord)
	if err != nil {
		log.Fatal().Err(err).Msg("build driver failed")
	}
	svc := service.New(drv, st, service.Config{
		Pool:             pool,
		Image:            cfg.DefaultImage(),
		FinalizeTimeout:  cfg.FinalizeTimeout(),
		Resources:        cfg.ResourcePolicy(),
		OrphanGCInterval: cfg.OrphanGCInterval(),
		OrphanGCMinAge:   cfg.OrphanGCMinAge(),
	})

	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if coord == nil || coord.Due(ctx, "reconcile", 50*time.Second) {
				svc.ReconcileOnStartup(ctx)
			}
			cancel()
			if coord == nil {
				return
			}
			<-tick.C
		}
	}()
	if cfg.OrphanGC.Enabled {
		go svc.RunOrphanGC(context.Background())
	}
	router := api.NewControlRouter(api.NewHandler(svc), cfg)
	if addr == "" {
		if err := runPool(pool, router); err != nil {
			log.Fatal().Err(err).Msg("runner failed")
		}
		return
	}
	server := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
				defer cancel()
				if coord.Ready(ctx) != nil {
					http.Error(w, "unavailable", 503)
					return
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			router.ServeHTTP(w, r)
		})}
	if err := server.ListenAndServe(); err != nil {
		log.Fatal().Err(err).Msg("control server failed")
	}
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
		return e2bdriver.New(e2bdriver.Options{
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
