package installation

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type SandboxTuner = api.SandboxTuner

// SettingsService is the DB override layer for platform scheduling params. It
// resolves effective values (env > DB > config-file > default), persists UI
// edits, and applies them to the sandbox service.
type SettingsService struct {
	mu        sync.Mutex
	last      []api.SettingItem
	store     store.Store
	sbx       SandboxTuner
	getConfig func() *config.Config
}

func NewSettingsService(db *gorm.DB, sbx SandboxTuner, getConfig func() *config.Config) *SettingsService {
	return &SettingsService{store: store.New(db), sbx: sbx, getConfig: getConfig}
}

var _ api.Settings = (*SettingsService)(nil)

// knob describes one tunable: its floor, its optional env lock, and how to
// read the config-file/default fallback value.
type knob struct {
	key     string
	min     int
	max     int    // 0 = no ceiling
	envVar  string // "" when there is no env override for this knob
	fromCfg func(*config.Config) int
}

func knobs() []knob {
	return []knob{
		{api.KeySandboxIdleTTLMin, 1, api.MaxSandboxIdleTTLMinutes, "",
			func(c *config.Config) int { return c.IdleTTLMinutes }},
		{api.KeyMaxSandboxes, 1, 0, "",
			func(c *config.Config) int { return c.MaxSandboxes }},
		{api.KeySandboxMemoryMB, 0, 0, "GRASP_SANDBOX_MEMORY_MB",
			func(c *config.Config) int { return c.MemoryMB }},
		{api.KeyAgentIdleMin, 2, 120, "GRASP_CHAT_IDLE_SEC",
			func(c *config.Config) int { return (c.ChatIdleTimeoutSeconds + 59) / 60 }},
	}
}

// Effective returns every knob's current effective value with provenance.
func (s *SettingsService) Effective() []api.SettingItem {
	return s.refresh(context.Background())
}

// Serialize reads with publication so a slow poll cannot overwrite a newer
// local update. Keep the last good limits during a transient database error.
func (s *SettingsService) refresh(ctx context.Context) []api.SettingItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.getConfig()
	all := knobs()
	keys := make([]string, len(all))
	for i, k := range all {
		keys[i] = k.key
	}
	overrides, err := s.store.ReadSettings(ctx, keys)
	if err != nil && s.last != nil {
		return slices.Clone(s.last)
	}
	out := make([]api.SettingItem, 0, len(all))
	for _, k := range all {
		val, src, locked := resolve(k, cfg, overrides[k.key])
		out = append(out, api.SettingItem{
			Key: k.key, Value: val,
			Min: k.min, Max: k.max, Source: src, Locked: locked,
		})
	}
	if s.sbx != nil && err == nil {
		s.sbx.ApplySandboxLimits(sandboxLimits(cfg, out))
	}
	if err == nil {
		s.last = slices.Clone(out)
	}
	return out
}

// Value returns one knob's effective value (0 for an unknown key).
func (s *SettingsService) Value(key string) int {
	for _, it := range s.Effective() {
		if it.Key == key {
			return it.Value
		}
	}
	return 0
}

// Brand returns normalized instance-level brand overrides. Empty values mean
// callers should use their built-in, locale-aware defaults.
func (s *SettingsService) Brand() api.BrandSettings {
	name := strings.TrimSpace(s.dbString(api.KeyBrandProductName))
	return api.BrandSettings{
		ProductName:  name,
		HomeSubtitle: s.dbString(api.KeyBrandHomeSubtitle),
	}
}

func settingInt(raw string) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	return v, err == nil
}

// resolve applies the precedence env > DB > config(file/default) for one knob.
// The config snapshot already folds env over file over default, so when a knob
// is env-locked its config value is exactly the env value.
func resolve(k knob, cfg *config.Config, override string) (value int, source api.SettingSource, locked bool) {
	cfgVal := k.fromCfg(cfg)
	if k.envVar != "" && os.Getenv(k.envVar) != "" {
		return cfgVal, api.SettingSourceEnv, true
	}
	if v, ok := settingInt(override); ok {
		return v, api.SettingSourceDB, false
	}
	return cfgVal, api.SettingSourceConfig, false
}

// UpdateWithBrand validates the complete patch before writing, then persists
// scheduling and brand values in one transaction.
func (s *SettingsService) UpdateWithBrand(patch map[string]int, brand api.BrandPatch) ([]api.SettingItem, error) {
	if err := validateSettingsPatch(patch); err != nil {
		return nil, err
	}
	if err := validateBrandPatch(brand); err != nil {
		return nil, err
	}
	if err := s.store.SettingsTransaction(func(tx store.Store) error {
		for _, k := range knobs() {
			v, ok := patch[k.key]
			if !ok || (k.envVar != "" && os.Getenv(k.envVar) != "") {
				continue
			}
			if err := tx.SaveSetting(k.key, strconv.Itoa(v)); err != nil {
				return err
			}
		}
		if brand.ProductName != nil {
			if err := tx.SaveSetting(api.KeyBrandProductName, strings.TrimSpace(*brand.ProductName)); err != nil {
				return err
			}
		}
		if brand.HomeSubtitle != nil {
			if err := tx.SaveSetting(api.KeyBrandHomeSubtitle, strings.TrimSpace(*brand.HomeSubtitle)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.Effective(), nil
}

func validateSettingsPatch(patch map[string]int) error {
	known := make(map[string]bool)
	for _, k := range knobs() {
		known[k.key] = true
	}
	for key := range patch {
		if !known[key] {
			return fmt.Errorf("unknown setting %q", key)
		}
	}
	for _, k := range knobs() {
		v, ok := patch[k.key]
		if !ok {
			continue
		}
		if k.key == api.KeySandboxMemoryMB && v > 0 && v < 1024 {
			return apperr.New(http.StatusBadRequest, identitycodes.SettingMemoryTooSmall, "sandbox memory must be 0 (follow the gateway) or at least 1024 MiB", nil)
		}
		if v < k.min {
			return apperr.New(http.StatusBadRequest, identitycodes.SettingBelowMin, fmt.Sprintf("%s cannot be less than %d", k.key, k.min), map[string]any{"setting": k.key, "min": k.min})
		}
		if k.max > 0 && v > k.max {
			return apperr.New(http.StatusBadRequest, identitycodes.SettingAboveMax, fmt.Sprintf("%s cannot be greater than %d", k.key, k.max), map[string]any{"setting": k.key, "max": k.max})
		}
	}
	return nil
}

func validateBrandPatch(patch api.BrandPatch) error {
	if patch.ProductName != nil && len([]rune(strings.TrimSpace(*patch.ProductName))) > api.BrandProductNameMaxLength {
		return apperr.New(http.StatusBadRequest, identitycodes.BrandProductNameTooLong, fmt.Sprintf("the product name can have at most %d characters", api.BrandProductNameMaxLength), map[string]any{"max": api.BrandProductNameMaxLength})
	}
	if patch.HomeSubtitle != nil && len([]rune(strings.TrimSpace(*patch.HomeSubtitle))) > api.BrandHomeSubtitleMaxLength {
		return apperr.New(http.StatusBadRequest, identitycodes.BrandHomeSubtitleTooLong, fmt.Sprintf("the home subtitle can have at most %d characters", api.BrandHomeSubtitleMaxLength), map[string]any{"max": api.BrandHomeSubtitleMaxLength})
	}
	return nil
}

// Bind attaches runtime components after startup and pushes the
// effective values onto them.
func (s *SettingsService) Bind(sbx SandboxTuner) {
	s.mu.Lock()
	s.sbx = sbx
	s.mu.Unlock()
	s.apply()
}

func (s *SettingsService) apply() { s.Effective() }

// WatchSandboxLimits also refreshes nodes that never serve settings requests.
// The owner cancels the loop before closing the database.
func (s *SettingsService) WatchSandboxLimits(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll, cancel := context.WithTimeout(ctx, interval)
			s.refresh(poll)
			cancel()
		}
	}
}

func sandboxLimits(cfg *config.Config, items []api.SettingItem) api.SandboxLimits {
	limits := api.SandboxLimits{AgentIdleTimeout: time.Duration(cfg.ChatIdleTimeoutSeconds) * time.Second}
	for _, item := range items {
		val, source := item.Value, item.Source
		switch item.Key {
		case api.KeySandboxIdleTTLMin:
			limits.IdleTTL = time.Duration(val) * time.Minute
		case api.KeyMaxSandboxes:
			limits.MaxSandboxes = val
		case api.KeySandboxMemoryMB:
			limits.MemoryMB = val
		case api.KeyAgentIdleMin:
			// The config value is in seconds. Only a database override uses minutes.
			if source == api.SettingSourceDB {
				limits.AgentIdleTimeout = time.Duration(val) * time.Minute
			}
		}
	}
	return limits
}

func (s *SettingsService) dbString(key string) string {
	value, err := s.store.ReadSetting(key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}
