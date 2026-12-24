package installation

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func TestSettingsOnSecondController(t *testing.T) {
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "")
	t.Setenv("GRASP_CHAT_IDLE_SEC", "")
	db := databasetest.TemporarySQLite(t)
	cfg := func() *config.Config {
		return &config.Config{IdleTTLMinutes: 60, MaxSandboxes: 10, MemoryMB: 4096, ChatIdleTimeoutSeconds: 600}
	}
	a, b := NewSettingsService(db, nil, cfg), NewSettingsService(db, nil, cfg)
	first, second := &fakeSbxTuner{}, &fakeSbxTuner{}
	a.Bind(first)
	b.Bind(second)
	if _, err := a.UpdateWithBrand(map[string]int{api.KeySandboxMemoryMB: 8192, api.KeyAgentIdleMin: 20}, api.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	if b.Value(api.KeySandboxMemoryMB) != 8192 || b.Value(api.KeyAgentIdleMin) != 20 || first.MemoryMB != 8192 || first.AgentIdleTimeout != 20*time.Minute {
		t.Fatal("settings not committed")
	}
	if second.MemoryMB != 8192 || second.AgentIdleTimeout != 20*time.Minute {
		t.Errorf("peer reports 8192 MiB / 20m but its runtime still uses %d MiB / %s", second.MemoryMB, second.AgentIdleTimeout)
	}
	if err := db.Callback().Query().Before("gorm:query").Register("test:settings-offline", func(tx *gorm.DB) {
		_ = tx.AddError(errors.New("settings unavailable"))
	}); err != nil {
		t.Fatal(err)
	}
	if b.Value(api.KeySandboxMemoryMB) != 8192 || second.MemoryMB != 8192 || second.AgentIdleTimeout != 20*time.Minute {
		t.Fatal("read failure replaced the last good limits")
	}
}

type limitDelivery chan api.SandboxLimits

func (delivery limitDelivery) ApplySandboxLimits(limits api.SandboxLimits) {
	select {
	case delivery <- limits:
	default:
	}
}

func TestSettingsRefreshWithoutRequests(t *testing.T) {
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "")
	t.Setenv("GRASP_CHAT_IDLE_SEC", "90")
	db := databasetest.TemporarySQLite(t)
	cfg := func() *config.Config { return &config.Config{MemoryMB: 4096, ChatIdleTimeoutSeconds: 90} }
	first := NewSettingsService(db, nil, cfg)
	delivery := make(limitDelivery, 1)
	peer := NewSettingsService(db, delivery, cfg)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { defer close(stopped); peer.WatchSandboxLimits(ctx, 5*time.Millisecond) }()
	defer func() { cancel(); <-stopped }()
	if _, err := first.UpdateWithBrand(map[string]int{api.KeySandboxMemoryMB: 8192}, api.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case limits := <-delivery:
			if limits.AgentIdleTimeout != 90*time.Second {
				t.Fatal(limits)
			}
			if limits.MemoryMB == 8192 {
				return
			}
		case <-deadline:
			t.Fatal("peer did not refresh settings")
		}
	}
}
