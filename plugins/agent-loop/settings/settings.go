// Package settings owns agent-loop deployment options and their environment overrides.
package settings

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/config/source"
)

type EngineConfig struct {
	MaxConcurrentTurns int `yaml:"max_concurrent_turns"`
	// ProfilesRoot is where skill profiles (rules) are stored.
	ProfilesRoot string `yaml:"profiles_root"`
}

func (engine *EngineConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_MAX_CONCURRENT_TURNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = -1
		}
		engine.MaxConcurrentTurns = n
	}

	if v := env("GRASP_PROFILES_ROOT"); v != "" {
		engine.ProfilesRoot = v
	}
}

func (engine *EngineConfig) SetDefaults() {
	if engine.ProfilesRoot == "" {
		engine.ProfilesRoot = "data/profiles"
	}
}

func (engine EngineConfig) Validate() error {
	if engine.MaxConcurrentTurns < 0 {
		return fmt.Errorf("engine.max_concurrent_turns must be nonnegative")
	}
	return nil
}

// SharedAgentRoot derives the shared-config root next to profiles
// (data/profiles → data/shared-agent).
func (engine EngineConfig) SharedAgentRoot() string {
	profilesRoot := strings.TrimSpace(engine.ProfilesRoot)
	if profilesRoot == "" {
		profilesRoot = "data/profiles"
	}
	return filepath.Join(filepath.Dir(profilesRoot), "shared-agent")
}

// BrowserConfig configures the server-side VNC preview path. Each preview
// sandbox embeds Xvfb+Chromium+x11vnc+websockify; the platform dials that
// sandbox over CDP/websockify (no global browser pool). See plugins/agent-loop/browser.
// VNC preview is always available.
type BrowserConfig struct {
	// MaxTabs caps globally concurrent preview tabs (one per viewer session).
	MaxTabs int `yaml:"max_tabs"`
	// MaxTabsPerContainer caps tabs per sandbox desktop; VNC shows one X display
	// per sandbox, so the default is 1.
	MaxTabsPerContainer int `yaml:"max_tabs_per_container"`
	// TabIdleTTLSeconds frees a tab with no activity for this long. 0 = 300.
	TabIdleTTLSeconds int `yaml:"tab_idle_ttl_seconds"`
	// ContainerIdleTTLSeconds drops a cached CDP attachment after the sandbox
	// has held zero tabs for this long (does not destroy the sandbox). 0 = 600.
	ContainerIdleTTLSeconds int `yaml:"container_idle_ttl_seconds"`
	// DesktopIdleTTLSeconds releases a sandbox's preview page after no viewer has
	// been attached for this long. A page the platform opened is closed; the
	// Agent's own page is only detached. 0 keeps the page (and its screen state)
	// until the sandbox goes away.
	DesktopIdleTTLSeconds int `yaml:"desktop_idle_ttl_seconds"`
}

// TabIdleTTL returns the per-tab idle lifetime before it is freed.
func (c BrowserConfig) TabIdleTTL() time.Duration {
	return time.Duration(c.TabIdleTTLSeconds) * time.Second
}

// ContainerIdleTTL returns how long an empty Chromium container is kept.
func (c BrowserConfig) ContainerIdleTTL() time.Duration {
	return time.Duration(c.ContainerIdleTTLSeconds) * time.Second
}

// DesktopIdleTTL returns how long an unwatched sandbox preview page is kept
// (0 = for the sandbox's lifetime).
func (c BrowserConfig) DesktopIdleTTL() time.Duration {
	return time.Duration(c.DesktopIdleTTLSeconds) * time.Second
}

func (c *BrowserConfig) SetDefaults() {
	if c.MaxTabs == 0 {
		c.MaxTabs = 16
	}
	if c.MaxTabsPerContainer == 0 {
		// One X desktop per sandbox; multiple viewers on the same sandbox share it.
		c.MaxTabsPerContainer = 1
	}
	if c.TabIdleTTLSeconds == 0 {
		c.TabIdleTTLSeconds = 300
	}
	if c.ContainerIdleTTLSeconds == 0 {
		c.ContainerIdleTTLSeconds = 600
	}
}
