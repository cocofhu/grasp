package config

import "context"

// Bootstrap contains host inputs available before project services exist.
// Plugin-private settings are decoded separately through registry.Env.
type Bootstrap struct {
	Context       context.Context
	Config        *Config
	CurrentConfig func() *Config
}

func NewBootstrap(ctx context.Context, cfg *Config) Bootstrap {
	return Bootstrap{Context: ctx, Config: cfg, CurrentConfig: GetConfig}
}
