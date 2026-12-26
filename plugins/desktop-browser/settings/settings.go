// Package settings owns the optional desktop viewer configuration.
package settings

import "time"

type Config struct {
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
func (c Config) TabIdleTTL() time.Duration {
	return time.Duration(c.TabIdleTTLSeconds) * time.Second
}

// ContainerIdleTTL returns how long an empty Chromium container is kept.
func (c Config) ContainerIdleTTL() time.Duration {
	return time.Duration(c.ContainerIdleTTLSeconds) * time.Second
}

// DesktopIdleTTL returns how long an unwatched sandbox preview page is kept
// (0 = for the sandbox's lifetime).
func (c Config) DesktopIdleTTL() time.Duration {
	return time.Duration(c.DesktopIdleTTLSeconds) * time.Second
}

func (c *Config) SetDefaults() {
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
