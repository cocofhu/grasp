package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/cocofhu/grasp/internal/previewexpose"
)

// IDs are durable routing keys, not backend names. Each sandbox keeps its
// connection across changes to the default. APIKeyEnv names a deployment secret.
type GatewayConnectionConfig struct {
	ID            string                         `yaml:"id"`
	URL           string                         `yaml:"url"`
	APIKey        string                         `yaml:"api_key" json:"-"`
	APIKeyEnv     string                         `yaml:"api_key_env"`
	Transport     previewexpose.GatewayTransport `yaml:"transport"`
	Profile       string                         `yaml:"profile"`
	PreviewExpose *PreviewExposeConfig           `yaml:"preview_expose"`
}

var gatewayIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// PreviewProxyHardening reports whether the path preview proxy and public
// preview-api proxy should enforce generation binding, injector upstream
// verification, and provider header stripping.
func (s SandboxConfig) PreviewProxyHardening() bool {
	return s.PrivateEndpoints || s.UsesGatewayTransport() || s.UsesRunner()
}

func (s SandboxConfig) UsesRunner() bool {
	return len(s.Gateways) > 0 && s.Gateways[0].Transport == previewexpose.TransportRunner
}

func (s SandboxConfig) UsesGatewayTransport() bool {
	for _, g := range s.Gateways {
		if g.Transport == previewexpose.TransportGateway || g.Transport == previewexpose.TransportUnset {
			return true
		}
	}
	return false
}

func (s SandboxConfig) ValidateGateways() error {
	if len(s.Gateways) == 0 {
		return fmt.Errorf("sandbox.gateways requires at least one connection")
	}
	if len(s.Gateways) > 1 && s.DefaultGateway == "" {
		return fmt.Errorf("sandbox.default_gateway is required with multiple connections")
	}
	ids, urls := map[string]bool{}, map[string]bool{}
	for _, g := range s.Gateways {
		if !gatewayIDPattern.MatchString(g.ID) || ids[g.ID] {
			return fmt.Errorf("sandbox.gateways: invalid or duplicate id %q", g.ID)
		}
		ids[g.ID] = true
		if err := validateGatewayConnection(g.ID, g.URL, g.Transport, g.APIKey, g.APIKeyEnv); err != nil {
			return err
		}
		if (g.Transport == previewexpose.TransportRunner) != s.UsesRunner() {
			return fmt.Errorf("runner pools require a dedicated installation")
		}
		if g.Transport == previewexpose.TransportRunner {
			continue
		}
		u := strings.TrimRight(g.URL, "/")
		if urls[u] {
			return fmt.Errorf("sandbox.gateways: duplicate URL for %q", g.ID)
		}
		urls[u] = true
	}
	if s.DefaultGateway != "" && !ids[s.DefaultGateway] {
		return fmt.Errorf("sandbox.default_gateway %q is not configured", s.DefaultGateway)
	}
	return nil
}

func validateGatewayConnection(id, rawURL string, transport previewexpose.GatewayTransport, key, keyEnv string) error {
	if transport == previewexpose.TransportRunner {
		if rawURL != "" || (key == "") == (keyEnv == "") || strings.ContainsAny(key, "\r\n\t ") {
			return fmt.Errorf("runner %q requires one credential and no server-side URL", id)
		}
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || !previewexpose.HTTPScheme(u.Scheme).Valid() || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("sandbox gateway %q requires an HTTP(S) URL without credentials, query or fragment", id)
	}
	if transport != previewexpose.TransportUnset && transport != previewexpose.TransportDirect && transport != previewexpose.TransportGateway {
		return fmt.Errorf("sandbox gateway %q transport must be direct or gateway", id)
	}
	if key != "" && keyEnv != "" {
		return fmt.Errorf("sandbox gateway %q must specify only one of api_key and api_key_env", id)
	}
	if transport != previewexpose.TransportDirect && strings.TrimSpace(key) == "" && strings.TrimSpace(keyEnv) == "" {
		return fmt.Errorf("sandbox gateway %q transport requires an API key", id)
	}
	if strings.ContainsAny(key, "\r\n") {
		return fmt.Errorf("sandbox gateway %q API key is not a valid header value", id)
	}
	return nil
}
