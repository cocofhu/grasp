package api

import "context"

// CapacityPolicy serializes sandbox reservations across replicas.
type CapacityPolicy interface {
	Acquire(context.Context) error
}

const (
	KeySandboxIdleTTLMin = "sandbox_idle_ttl_minutes"
	KeyMaxSandboxes      = "max_sandboxes"
	KeySandboxMemoryMB   = "sandbox_memory_mb"
	KeyAgentIdleMin      = "agent_idle_timeout_minutes"
	KeyBrandProductName  = "brand_product_name"
	KeyBrandHomeSubtitle = "brand_home_subtitle"

	BrandProductNameMaxLength  = 40
	BrandHomeSubtitleMaxLength = 80
)

// SettingItem displays a read-only startup setting.
type SettingItem struct {
	Key   string `json:"key"`
	Value int    `json:"value"`
}

type BrandSettings struct {
	ProductName  string `json:"product_name"`
	HomeSubtitle string `json:"home_subtitle"`
}

type BrandPatch struct {
	ProductName  *string `json:"brand_product_name"`
	HomeSubtitle *string `json:"brand_home_subtitle"`
}

type SettingsResponse struct {
	Brand BrandSettings `json:"brand"`
	Items []SettingItem `json:"items"`
}

type Settings interface {
	Read() (SettingsResponse, error)
	UpdateBrand(BrandPatch) error
}
