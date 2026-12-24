package main

import (
	"context"
	"flag"
	"fmt"
	"os"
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

func main() {
	logging.Init("sandbox-gateway")

	configPath := flag.String("config", envOr("SBGW_CONFIG", defaultConfigPath(imageConfigPath)), "path to config YAML")
	healthcheck := flag.Bool("healthcheck", false, "check the active Runner link and exit without initializing its driver")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal().Err(err).Str("config_path", *configPath).Msg("load config failed")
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

	var stateDirs []string
	if cfg.Driver == "e2b" {
		stateDirs = append(stateDirs, cfg.E2B.StateDir)
	}
	db, err := database.Open(cfg.Database, stateDirs...)
	if err != nil {
		log.Fatal().Err(err).Str("db_driver", cfg.Database.Driver).Msg("open database failed")
	}
	installationID, err := database.InstallationID(db)
	if err != nil {
		log.Fatal().Err(err).Msg("load Gateway installation identity")
	}
	drv, err := buildDriver(cfg, installationID)
	if err != nil {
		log.Fatal().Err(err).Str("driver", cfg.Driver).Msg("build driver failed")
	}
	st := store.New(db)
	if err := pool.ValidateStore(context.Background(), st); err != nil {
		log.Fatal().Err(err).Msg("pool does not own this database")
	}

	svc := service.New(drv, st, service.Config{
		Pool:             pool,
		Image:            cfg.DefaultImage(),
		FinalizeTimeout:  cfg.FinalizeTimeout(),
		Resources:        cfg.ResourcePolicy(),
		OrphanGCInterval: cfg.OrphanGCInterval(),
		OrphanGCMinAge:   cfg.OrphanGCMinAge(),
	})

	// Reconcile persisted records against live driver state on startup.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		svc.ReconcileOnStartup(ctx)
	}()

	if cfg.OrphanGC.Enabled {
		go svc.RunOrphanGC(context.Background())
	}

	h := api.NewHandler(svc)
	if err := runPool(pool, api.NewControlRouter(h, cfg)); err != nil {
		log.Fatal().Err(err).Msg("runner failed")
	}
}

func buildDriver(cfg *config.Config, installationID string) (driver.Driver, error) {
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
			OwnerID: installationID, StateDir: cfg.E2B.StateDir, Profiles: profiles,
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
