// Package settings owns preview-expose deployment options and their environment overrides.
package settings

import (
	"github.com/cocofhu/grasp/internal/config/source"
)

// PreviewConfig configures global defaults for browser-facing app previews.
type PreviewConfig struct {
	Expose PreviewExposeConfig `yaml:"expose"`
}

// PreviewExposeConfig selects how previews are exposed to browsers.
type PreviewExposeConfig struct {
	// Strategy is auto (default), subdomain, or none.
	Strategy  string                 `yaml:"strategy"`
	Subdomain PreviewSubdomainConfig `yaml:"subdomain"`
}

// PreviewSubdomainConfig configures wildcard subdomain preview origins.
type PreviewSubdomainConfig struct {
	// BaseURL is an HTTP(S) DNS origin whose wildcard subdomains route to Grasp.
	BaseURL string `yaml:"base_url"`
}

func (p *PreviewConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_PREVIEW_EXPOSE_STRATEGY"); v != "" {
		p.Expose.Strategy = v
	}
	if v := env("GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL"); v != "" {
		p.Expose.Subdomain.BaseURL = v
	}
}
