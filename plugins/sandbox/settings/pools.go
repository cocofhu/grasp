package settings

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// PoolConfig names a resource pool. Installed sandboxes keep their pool ID
// when an operator selects a different default for new allocations.
type PoolConfig struct {
	ID            string               `yaml:"id"`
	ControlURL    string               `yaml:"control_url" json:"-"`
	CAFile        string               `yaml:"ca_file" json:"-"`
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
	ConnID   string // sandbox.pools[].id
	Strategy string // Connection-level preview_expose.strategy ("" inherits global)
	BaseURL  string // Connection-level preview_expose.subdomain.base_url ("" inherits global)
}

var poolIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"
)

// A control endpoint is an origin, never a template for request paths.
// Do not include the supplied URL in diagnostics, even when parsing fails.
func validControlURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != schemeHTTP && u.Scheme != schemeHTTPS) || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(raw, "?#%") || strings.HasSuffix(u.Host, ":") ||
		(u.Path != "" && u.Path != "/") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	if strings.ContainsAny(u.Hostname(), ":[]") || strings.HasPrefix(u.Host, "[") {
		return net.ParseIP(u.Hostname()) != nil && strings.HasPrefix(u.Host, "[")
	}
	return !strings.ContainsAny(u.Host, "*\\")
}

func (c SandboxConfig) ValidatePools() error {
	if len(c.Pools) == 0 {
		return fmt.Errorf("sandbox.pools requires at least one pool")
	}
	if len(c.Pools) > 1 && c.DefaultPool == "" {
		return fmt.Errorf("sandbox.default_pool is required with multiple pools")
	}
	seen := make(map[string]bool, len(c.Pools))
	for _, pool := range c.Pools {
		if !poolIDPattern.MatchString(pool.ID) || seen[pool.ID] {
			return fmt.Errorf("sandbox.pools: invalid or duplicate id %q", pool.ID)
		}
		seen[pool.ID] = true
		if !validControlURL(pool.ControlURL) {
			return fmt.Errorf("gateway %q requires an HTTP(S) origin in control_url", pool.ID)
		}
		if pool.CAFile != "" && !strings.HasPrefix(pool.ControlURL, schemeHTTPS+"://") {
			return fmt.Errorf("gateway %q ca_file requires HTTPS", pool.ID)
		}
		if (pool.APIKey == "") == (pool.APIKeyEnv == "") || strings.ContainsAny(pool.APIKey+pool.APIKeyEnv, "\r\n\t ") || strings.Contains(pool.APIKeyEnv, "=") {
			return fmt.Errorf("gateway %q requires exactly one pool credential", pool.ID)
		}
	}
	if c.DefaultPool != "" && !seen[c.DefaultPool] {
		return fmt.Errorf("sandbox.default_pool %q is not configured", c.DefaultPool)
	}
	return nil
}

// PreviewConnections projects public policy inputs without forwarding Gateway credentials.
func (c SandboxConfig) PreviewConnections() []PreviewConnection {
	connections := make([]PreviewConnection, 0, len(c.Pools))
	for _, gateway := range c.Pools {
		connection := PreviewConnection{ConnID: gateway.ID}
		if opts := gateway.PreviewExpose; opts != nil {
			connection.Strategy = opts.Strategy
			connection.BaseURL = opts.Subdomain.BaseURL
		}
		connections = append(connections, connection)
	}
	return connections
}
