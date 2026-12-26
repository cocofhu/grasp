// Package settings owns application preview deployment options and their environment overrides.
package settings

import (
	source "github.com/cocofhu/grasp/kernel/config"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// PreviewConfig configures global defaults for browser-facing app previews.
type PreviewConfig struct {
	Expose sandbox.PreviewExposeConfig `yaml:"expose"`
}

func (p *PreviewConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_PREVIEW_EXPOSE_STRATEGY"); v != "" {
		p.Expose.Strategy = v
	}
	if v := env("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL"); v != "" {
		p.Expose.Subdomain.BaseURL = v
	}
}
