package api

import (
	"context"
	"time"
)

// CapacityPolicy reads the current installation limits and serializes admissions
// with settings updates on the transaction supplied by the caller.
type CapacityPolicy interface {
	Acquire(context.Context) error
	Limit(context.Context, int) (int, error)
	IdleTTL(context.Context, time.Duration) (time.Duration, error)
}

// SandboxLimits holds the effective settings for project allocation and Agent turns.
type SandboxLimits struct {
	IdleTTL          time.Duration
	MaxSandboxes     int
	MemoryMB         int
	AgentIdleTimeout time.Duration
}

const (
	// MaxSandboxIdleTTLMinutes is the largest whole-minute time.Duration.
	MaxSandboxIdleTTLMinutes = int((1<<63 - 1) / time.Minute)

	KeySandboxIdleTTLMin = "sandbox_idle_ttl_minutes"
	KeyMaxSandboxes      = "max_sandboxes"
	KeySandboxMemoryMB   = "sandbox_memory_mb"
	KeyAgentIdleMin      = "agent_idle_timeout_minutes"
	KeyBrandProductName  = "brand_product_name"
	KeyBrandHomeSubtitle = "brand_home_subtitle"

	BrandProductNameMaxLength  = 40
	BrandHomeSubtitleMaxLength = 80
)

// SettingSource identifies the effective source of an application setting.
//
//grasp:enum
type SettingSource string

const (
	SettingSourceEnv    SettingSource = "env"
	SettingSourceDB     SettingSource = "db"
	SettingSourceConfig SettingSource = "config"
)

// SettingItem identifies one effective scheduling setting and its provenance.
type SettingItem struct {
	Key    string        `json:"key"`
	Value  int           `json:"value"`
	Min    int           `json:"min"`
	Max    int           `json:"max,omitempty"`
	Source SettingSource `json:"source"`
	Locked bool          `json:"locked"`
}

type BrandSettings struct {
	ProductName  string `json:"product_name"`
	HomeSubtitle string `json:"home_subtitle"`
}

type BrandPatch struct {
	ProductName  *string
	HomeSubtitle *string
}

type SettingsPatch struct {
	SandboxIdleTTLMin *int    `json:"sandbox_idle_ttl_minutes"`
	MaxSandboxes      *int    `json:"max_sandboxes"`
	SandboxMemoryMB   *int    `json:"sandbox_memory_mb"`
	AgentIdleMin      *int    `json:"agent_idle_timeout_minutes"`
	BrandProductName  *string `json:"brand_product_name"`
	BrandHomeSubtitle *string `json:"brand_home_subtitle"`
}

type SettingsResponse struct {
	Brand BrandSettings `json:"brand"`
	Items []SettingItem `json:"items"`
}

type Settings interface {
	Effective() []SettingItem
	Value(string) int
	Brand() BrandSettings
	UpdateWithBrand(map[string]int, BrandPatch) ([]SettingItem, error)
}

// SandboxTuner is the slice of the sandbox service the settings layer drives.
type SandboxTuner interface {
	ApplySandboxLimits(SandboxLimits)
}
