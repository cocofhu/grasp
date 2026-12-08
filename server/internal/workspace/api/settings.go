package api

const (
	KeySandboxIdleTTLMin = "sandbox_idle_ttl_minutes"
	KeyMaxSandboxes      = "max_sandboxes"
	KeyNodeAutoRetryMax  = "node_auto_retry_max"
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
	NodeAutoRetryMax  *int    `json:"node_auto_retry_max"`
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
