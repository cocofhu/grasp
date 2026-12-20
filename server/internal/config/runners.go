package config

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

var runnerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func (s SandboxConfig) ValidateRunners() error {
	if len(s.Runners) == 0 {
		return fmt.Errorf("sandbox.runners requires at least one pool")
	}
	if len(s.Runners) > 1 && s.DefaultRunner == "" {
		return fmt.Errorf("sandbox.default_runner is required with multiple pools")
	}
	seen := make(map[string]bool, len(s.Runners))
	for _, pool := range s.Runners {
		if !runnerIDPattern.MatchString(pool.ID) || seen[pool.ID] {
			return fmt.Errorf("sandbox.runners: invalid or duplicate id %q", pool.ID)
		}
		seen[pool.ID] = true
		if (pool.APIKey == "") == (pool.APIKeyEnv == "") || strings.ContainsAny(pool.APIKey+pool.APIKeyEnv, "\r\n\t ") || strings.Contains(pool.APIKeyEnv, "=") {
			return fmt.Errorf("runner %q requires exactly one pool credential", pool.ID)
		}
	}
	if s.DefaultRunner != "" && !seen[s.DefaultRunner] {
		return fmt.Errorf("sandbox.default_runner %q is not configured", s.DefaultRunner)
	}
	return nil
}
