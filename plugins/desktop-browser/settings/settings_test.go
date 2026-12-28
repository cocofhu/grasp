package settings

import (
	"testing"
	"time"
)

func TestDesktopTTLs(t *testing.T) {
	c := &Config{}
	c.SetDefaults()
	if c.TabIdleTTL() <= 0 || c.ContainerIdleTTL() <= 0 {
		t.Fatalf("defaults: tab=%v cont=%v", c.TabIdleTTL(), c.ContainerIdleTTL())
	}
	c.TabIdleTTLSeconds = 120
	c.ContainerIdleTTLSeconds = 300
	if c.TabIdleTTL() != 120*time.Second || c.ContainerIdleTTL() != 300*time.Second {
		t.Fatalf("parsed: %v %v", c.TabIdleTTL(), c.ContainerIdleTTL())
	}
	if c.MaxTabs != 16 || c.MaxTabsPerContainer != 1 || c.DesktopIdleTTL() != 0 {
		t.Fatalf("defaults: %+v", c)
	}
	c.DesktopIdleTTLSeconds = 12
	c.SetDefaults()
	if c.DesktopIdleTTL() != 12*time.Second || c.TabIdleTTL() != 120*time.Second {
		t.Fatal("overrode configured TTL")
	}
}
