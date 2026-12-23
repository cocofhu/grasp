package settings

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/config/source"
)

// SSHGatewayConfig is the built-in SSH gateway. The SSH user name selects the
// sandbox ("sbx-<id>"); users authenticate with keys registered in Settings.
type SSHGatewayConfig struct {
	Enabled bool `yaml:"enabled"`
	// Listen is the TCP address the gateway binds, e.g. ":2222".
	Listen string `yaml:"listen"`
	// PublicHost and PublicPort are what users put in ~/.ssh/config. An empty
	// host means the host name the browser used; 0 port means the Listen port.
	PublicHost string `yaml:"public_host"`
	PublicPort int    `yaml:"public_port"`
	// HostKeyPath must be persistent and shared by replicas; it is created on first start.
	HostKeyPath        string `yaml:"host_key_path"`
	MaxConns           int    `yaml:"max_conns"`
	MaxConnsPerSandbox int    `yaml:"max_conns_per_sandbox"`
	// AdminsOnly limits the gateway to admin accounts.
	AdminsOnly bool `yaml:"admins_only"`
}

// ListenPort is the port part of Listen, or 0 when it has none.
func (g SSHGatewayConfig) ListenPort() int {
	_, port, err := net.SplitHostPort(g.Listen)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

func (g *SSHGatewayConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_SSH_GATEWAY_ENABLED"); v != "" {
		g.Enabled, _ = strconv.ParseBool(v)
	}
	if v := env("GRASP_SSH_GATEWAY_LISTEN"); v != "" {
		g.Listen = v
	}
	if v := env("GRASP_SSH_GATEWAY_PUBLIC_HOST"); v != "" {
		g.PublicHost = v
	}
	if v := env.Int("GRASP_SSH_GATEWAY_PUBLIC_PORT"); v != 0 {
		g.PublicPort = v
	}
	if v := env("GRASP_SSH_GATEWAY_HOST_KEY_PATH"); v != "" {
		g.HostKeyPath = v
	}
	if v := env.Int("GRASP_SSH_GATEWAY_MAX_CONNS"); v != 0 {
		g.MaxConns = v
	}
	if v := env.Int("GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX"); v != 0 {
		g.MaxConnsPerSandbox = v
	}
	if v := env("GRASP_SSH_GATEWAY_ADMINS_ONLY"); v != "" {
		g.AdminsOnly, _ = strconv.ParseBool(v)
	}
}

func (g *SSHGatewayConfig) SetDefaults() {
	if g.Listen == "" {
		g.Listen = ":2222"
	}
	if g.PublicPort == 0 {
		g.PublicPort = g.ListenPort()
	}
	if g.HostKeyPath == "" {
		g.HostKeyPath = "data/ssh-gateway/host_ed25519_key"
	}
	if g.MaxConns <= 0 {
		g.MaxConns = 200
	}
	if g.MaxConnsPerSandbox <= 0 {
		g.MaxConnsPerSandbox = 10
	}
}

func (g SSHGatewayConfig) Validate() error {
	if !g.Enabled {
		return nil
	}
	if port := g.ListenPort(); port < 1 || port > 65535 {
		return fmt.Errorf("ssh_gateway.listen must be host:port, got %q", g.Listen)
	}
	if g.PublicPort < 0 || g.PublicPort > 65535 {
		return fmt.Errorf("ssh_gateway.public_port must be a TCP port")
	}
	if strings.ContainsAny(g.PublicHost, " /:@\r\n") {
		return fmt.Errorf("ssh_gateway.public_host must be a host name")
	}
	return nil
}
