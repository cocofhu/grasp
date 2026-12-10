package main

import (
	"os"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/config"
)

// loadServerConfig handles one-shot commands before the server opens its
// long-lived database, sandbox gateway and HTTP listeners.
func loadServerConfig(args []string) (*config.Config, string) {
	// Config: single YAML file (CONFIG_PATH, default "config.yaml"); on K8s
	// it is typically mounted from a ConfigMap at deploy time.
	cfgPath := os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		cfgPath = "config.yaml"
	}
	if len(args) > 0 && args[0] == "storage-migrate" {
		if err := runStorageMigration(cfgPath, args[1:]); err != nil {
			log.Fatal().Err(err).Msg("storage migration failed")
		}
		return nil, cfgPath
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
	cfg := config.GetConfig()
	if setupCode {
		if err := printSetupCode(cfg); err != nil {
			log.Fatal().Err(err).Msg("issue installation code")
		}
		return nil, cfgPath
	}
	return cfg, cfgPath
}
