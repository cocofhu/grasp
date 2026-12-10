package workspace

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/config"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspace/internal/store"

	"gorm.io/gorm"
)

// ConcurrencyController is the slice of the engine the settings layer drives:
// changing the live run cap, which follows max_sandboxes. Defined here (consumer side) so the
// engine need not import services.
type ConcurrencyController interface {
	SetMaxConcurrent(n int)
}

// AutoRetryController is the optional slice of the engine that accepts the live
// node auto-retry cap. The concrete engine implements it; the settings layer
// type-asserts its ConcurrencyController to this so no constructor signature
// changes and test fakes that don't implement it are simply skipped.
type AutoRetryController interface {
	SetAutoRetryMax(n int)
}

// SandboxTuner is the slice of the sandbox service the settings layer drives.
type SandboxTuner interface {
	SetIdleTTL(time.Duration)
	SetMaxSandboxes(int)
}

// SettingsService is the DB override layer for platform scheduling params. It
// resolves effective values (env > DB > config-file > default), persists UI
// edits, and applies them to the running engine / sandbox service.
type SettingsService struct {
	store     store.Store
	conc      ConcurrencyController
	sbx       SandboxTuner
	getConfig func() *config.Config
}

func NewSettingsService(db *gorm.DB, conc ConcurrencyController, sbx SandboxTuner, getConfig func() *config.Config) *SettingsService {
	return &SettingsService{store: store.New(db), conc: conc, sbx: sbx, getConfig: getConfig}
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
		{api.KeySandboxIdleTTLMin, 1, 0, "",
			func(c *config.Config) int { return c.Sandbox.IdleTTLMinutes }},
		{api.KeyMaxSandboxes, 1, 0, "",
			func(c *config.Config) int { return c.Sandbox.MaxSandboxes }},
		{api.KeyNodeAutoRetryMax, 0, 0, "GRASP_NODE_AUTO_RETRY",
			func(c *config.Config) int { return c.Engine.NodeAutoRetryMax }},
		{api.KeySandboxMemoryMB, 0, 0, "GRASP_SANDBOX_MEMORY_MB",
			func(c *config.Config) int { return c.Sandbox.MemoryMB }},
		{api.KeyAgentIdleMin, 2, 120, "GRASP_CHAT_IDLE_SEC",
			func(c *config.Config) int { return (c.Sandbox.ChatIdleTimeoutSeconds + 59) / 60 }},
	}
}

// Effective returns every knob's current effective value with provenance.
func (s *SettingsService) Effective() []api.SettingItem {
	cfg := s.getConfig()
	out := make([]api.SettingItem, 0, len(knobs()))
	for _, k := range knobs() {
		val, src, locked := s.resolve(k, cfg)
		out = append(out, api.SettingItem{
			Key: k.key, Value: val,
			Min: k.min, Max: k.max, Source: src, Locked: locked,
		})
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

// resolve applies the precedence env > DB > config(file/default) for one knob.
// The config snapshot already folds env over file over default, so when a knob
// is env-locked its config value is exactly the env value.
func (s *SettingsService) resolve(k knob, cfg *config.Config) (value int, source api.SettingSource, locked bool) {
	cfgVal := k.fromCfg(cfg)
	if k.envVar != "" && os.Getenv(k.envVar) != "" {
		return cfgVal, api.SettingSourceEnv, true
	}
	if v, ok := s.dbInt(k.key); ok {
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
	s.apply()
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
			return apperr.New(http.StatusBadRequest, apperr.SettingMemoryTooSmall, "sandbox memory must be 0 (follow the gateway) or at least 1024 MiB", nil)
		}
		if v < k.min {
			return apperr.New(http.StatusBadRequest, apperr.SettingBelowMin, fmt.Sprintf("%s cannot be less than %d", k.key, k.min), map[string]any{"setting": k.key, "min": k.min})
		}
		if k.max > 0 && v > k.max {
			return apperr.New(http.StatusBadRequest, apperr.SettingAboveMax, fmt.Sprintf("%s cannot be greater than %d", k.key, k.max), map[string]any{"setting": k.key, "max": k.max})
		}
	}
	return nil
}

func validateBrandPatch(patch api.BrandPatch) error {
	if patch.ProductName != nil && len([]rune(strings.TrimSpace(*patch.ProductName))) > api.BrandProductNameMaxLength {
		return apperr.New(http.StatusBadRequest, apperr.BrandProductNameTooLong, fmt.Sprintf("the product name can have at most %d characters", api.BrandProductNameMaxLength), map[string]any{"max": api.BrandProductNameMaxLength})
	}
	if patch.HomeSubtitle != nil && len([]rune(strings.TrimSpace(*patch.HomeSubtitle))) > api.BrandHomeSubtitleMaxLength {
		return apperr.New(http.StatusBadRequest, apperr.BrandHomeSubtitleTooLong, fmt.Sprintf("the home subtitle can have at most %d characters", api.BrandHomeSubtitleMaxLength), map[string]any{"max": api.BrandHomeSubtitleMaxLength})
	}
	return nil
}

// Bind attaches runtime components after startup and pushes the
// effective values onto them.
func (s *SettingsService) Bind(conc ConcurrencyController, sbx SandboxTuner) {
	s.conc, s.sbx = conc, sbx
	s.apply()
}

// apply computes the effective values and drives the runtime components.
func (s *SettingsService) apply() {
	m := map[string]int{}
	idleFromCfg := true
	for _, it := range s.Effective() {
		m[it.Key] = it.Value
		if it.Key == api.KeyAgentIdleMin {
			idleFromCfg = it.Source != api.SettingSourceDB
		}
	}
	if s.conc != nil {
		s.conc.SetMaxConcurrent(m[api.KeyMaxSandboxes])
		// The concrete engine also accepts the live node auto-retry cap.
		if ar, ok := s.conc.(AutoRetryController); ok {
			ar.SetAutoRetryMax(m[api.KeyNodeAutoRetryMax])
		}
	}
	if s.sbx != nil {
		s.sbx.SetIdleTTL(time.Duration(m[api.KeySandboxIdleTTLMin]) * time.Minute)
		s.sbx.SetMaxSandboxes(m[api.KeyMaxSandboxes])
	}
	sandbox.SetDefaultMemoryMB(m[api.KeySandboxMemoryMB])
	if idleFromCfg {
		// The config value is in seconds; keep it exact.
		sandbox.SetAgentIdleTimeout(s.getConfig().ChatIdleTimeout())
	} else {
		sandbox.SetAgentIdleTimeout(time.Duration(m[api.KeyAgentIdleMin]) * time.Minute)
	}
}

func (s *SettingsService) dbInt(key string) (int, bool) {
	value, err := s.store.ReadSetting(key)
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, false
	}
	return v, true
}

func (s *SettingsService) dbString(key string) string {
	value, err := s.store.ReadSetting(key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}
