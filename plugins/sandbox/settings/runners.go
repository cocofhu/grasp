package settings

import (
	"fmt"
	"regexp"
	"strings"
)

// RunnerConfig names a resource pool. Installed sandboxes keep their pool ID
// when an operator selects a different default for new allocations.
type RunnerConfig struct {
	ID            string               `yaml:"id"`
	APIKey        string               `yaml:"api_key" json:"-"`
	APIKeyEnv     string               `yaml:"api_key_env"`
	Profile       string               `yaml:"profile"`
	PreviewExpose *PreviewExposeConfig `yaml:"preview_expose"`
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

// PreviewConnection describes one gateway connection's preview exposure inputs.
type PreviewConnection struct {
	ConnID   string // sandbox.runners[].id
	Strategy string // Connection-level preview_expose.strategy ("" inherits global)
	BaseURL  string // Connection-level preview_expose.subdomain.base_url ("" inherits global)
}

var runnerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func (c SandboxConfig) ValidateRunners() error {
	if len(c.Runners) == 0 {
		return fmt.Errorf("sandbox.runners requires at least one pool")
	}
	if len(c.Runners) > 1 && c.DefaultRunner == "" {
		return fmt.Errorf("sandbox.default_runner is required with multiple pools")
	}
	seen := make(map[string]bool, len(c.Runners))
	for _, pool := range c.Runners {
		if !runnerIDPattern.MatchString(pool.ID) || seen[pool.ID] {
			return fmt.Errorf("sandbox.runners: invalid or duplicate id %q", pool.ID)
		}
		seen[pool.ID] = true
		if (pool.APIKey == "") == (pool.APIKeyEnv == "") || strings.ContainsAny(pool.APIKey+pool.APIKeyEnv, "\r\n\t ") || strings.Contains(pool.APIKeyEnv, "=") {
			return fmt.Errorf("runner %q requires exactly one pool credential", pool.ID)
		}
	}
	if c.DefaultRunner != "" && !seen[c.DefaultRunner] {
		return fmt.Errorf("sandbox.default_runner %q is not configured", c.DefaultRunner)
	}
	return nil
}

// PreviewConnections projects public policy inputs without forwarding Runner credentials.
func (c SandboxConfig) PreviewConnections() []PreviewConnection {
	connections := make([]PreviewConnection, 0, len(c.Runners))
	for _, runner := range c.Runners {
		connection := PreviewConnection{ConnID: runner.ID}
		if opts := runner.PreviewExpose; opts != nil {
			connection.Strategy = opts.Strategy
			connection.BaseURL = opts.Subdomain.BaseURL
		}
		connections = append(connections, connection)
	}
	return connections
}
