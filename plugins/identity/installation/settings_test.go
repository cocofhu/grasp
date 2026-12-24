package installation

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/api/capacity"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

type fakeSbxTuner struct {
	api.SandboxLimits
}

func (f *fakeSbxTuner) ApplySandboxLimits(limits api.SandboxLimits) { f.SandboxLimits = limits }

func TestSandboxIdleDurationBoundary(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sbx := &fakeSbxTuner{}
	settings := NewSettingsService(db, sbx, func() *config.Config { return &config.Config{} })
	const maxMinutes = int((1<<63 - 1) / time.Minute)
	items, err := settings.UpdateWithBrand(map[string]int{api.KeySandboxIdleTTLMin: maxMinutes}, api.BrandPatch{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Key == api.KeySandboxIdleTTLMin && (item.Max != maxMinutes || item.Value != maxMinutes) {
			t.Fatalf("idle setting: %+v", item)
		}
	}
	_, err = settings.UpdateWithBrand(map[string]int{api.KeySandboxIdleTTLMin: maxMinutes + 1}, api.BrandPatch{})
	if !hasCode(err, identitycodes.SettingAboveMax) {
		t.Fatalf("duration overflow accepted: %v", err)
	}
	ttl, err := capacity.NewLock(db).IdleTTL(t.Context(), time.Minute)
	if err != nil || ttl != time.Duration(maxMinutes)*time.Minute || sbx.IdleTTL != ttl {
		t.Fatalf("stored=%v applied=%v error=%v", ttl, sbx.IdleTTL, err)
	}
}

func TestSettingsServiceEffectiveAndUpdate(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 1200,
	}
	sbx := &fakeSbxTuner{}
	svc := NewSettingsService(db, sbx, func() *config.Config { return cfg })

	items := svc.Effective()
	if len(items) != 4 {
		t.Fatalf("items: %d", len(items))
	}
	updated, err := svc.UpdateWithBrand(map[string]int{
		api.KeySandboxIdleTTLMin: 45,
		api.KeyMaxSandboxes:      8,
		api.KeySandboxMemoryMB:   12288,
		api.KeyAgentIdleMin:      30,
	}, api.BrandPatch{})

	if err != nil {
		t.Fatal(err)
	}
	if len(updated) != 4 {
		t.Fatalf("updated: %d", len(updated))
	}
	if sbx.MaxSandboxes != 8 || sbx.IdleTTL != 45*time.Minute {
		t.Fatalf("apply: sbx=%+v", sbx)
	}
	if got := sbx.MemoryMB; got != 12288 {
		t.Fatalf("sandbox memory default: got %d, want 12288", got)
	}
	if got := sbx.AgentIdleTimeout; got != 30*time.Minute {
		t.Fatalf("agent idle: got %s, want 30m", got)
	}
	late := NewSettingsService(db, nil, func() *config.Config { return cfg })
	if got := late.Value(api.KeyMaxSandboxes); got != 8 {
		t.Fatalf("value before bind: %d", got)
	}
	lateSbx := &fakeSbxTuner{}
	late.Bind(lateSbx)
	if lateSbx.SandboxLimits != sbx.SandboxLimits {
		t.Fatalf("bind: sbx=%+v", lateSbx)
	}
	svc.apply()
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeyAgentIdleMin: 121}, api.BrandPatch{}); !hasCode(err, identitycodes.SettingAboveMax) || err.(*apperr.Error).Params["max"] != 120 {
		t.Fatalf("expected agent idle max validation error, got %v", err)
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeyAgentIdleMin: 1}, api.BrandPatch{}); err == nil {
		t.Fatal("expected agent idle min validation error")
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeyMaxSandboxes: 0}, api.BrandPatch{}); err == nil {
		t.Fatal("expected sandbox min validation error")
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeySandboxMemoryMB: 512}, api.BrandPatch{}); err == nil {
		t.Fatal("expected sandbox memory min validation error")
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeySandboxMemoryMB: 0}, api.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	svc.apply()
	if sbx.MemoryMB != 0 {
		t.Fatal("saved zero did not clear the memory override on update and restart")
	}

}

func TestSettingsServiceEnvLocked(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{MemoryMB: 4096}
	t.Setenv("GRASP_SANDBOX_MEMORY_MB", "4096")
	sbx := &fakeSbxTuner{}
	svc := NewSettingsService(db, sbx, func() *config.Config { return cfg })
	items := svc.Effective()
	var locked bool
	for _, it := range items {
		if it.Key == api.KeySandboxMemoryMB {
			locked = it.Locked
			if it.Source != "env" {
				t.Fatalf("env item: %+v", it)
			}
		}
	}
	if !locked {
		t.Fatal("expected env locked")
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeySandboxMemoryMB: 8192}, api.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	if got := sbx.MemoryMB; got != 4096 {
		t.Fatalf("apply should keep env value, got %d", got)
	}
}

func TestSettingsServiceAgentIdleFromConfigKeepsSeconds(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{ChatIdleTimeoutSeconds: 90}
	t.Setenv("GRASP_CHAT_IDLE_SEC", "90")
	sbx := &fakeSbxTuner{}
	svc := NewSettingsService(db, sbx, func() *config.Config { return cfg })
	for _, it := range svc.Effective() {
		if it.Key == api.KeyAgentIdleMin && (it.Value != 2 || !it.Locked || it.Max != 120) {
			t.Fatalf("idle item: %+v", it)
		}
	}
	svc.apply()
	if got := sbx.AgentIdleTimeout; got != 90*time.Second {
		t.Fatalf("agent idle: got %s, want 90s", got)
	}
}

func TestSettingsServiceReadsLiveConfig(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_CHAT_IDLE_SEC", "")
	current := &config.Config{ChatIdleTimeoutSeconds: 90}
	sbx := &fakeSbxTuner{}
	svc := NewSettingsService(db, sbx, func() *config.Config { return current })
	if got := svc.Value(api.KeyAgentIdleMin); got != 2 {
		t.Fatalf("initial agent idle: got %d minutes, want 2", got)
	}
	current = &config.Config{ChatIdleTimeoutSeconds: 137}
	if got := svc.Value(api.KeyAgentIdleMin); got != 3 {
		t.Fatalf("reloaded agent idle: got %d minutes, want 3", got)
	}
	svc.apply()
	if got := sbx.AgentIdleTimeout; got != 137*time.Second {
		t.Fatalf("applied agent idle: got %s, want 137s", got)
	}
}

func TestSettingsServiceDBOverride(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{MaxSandboxes: 5}
	svc := NewSettingsService(db, nil, func() *config.Config { return cfg })
	if err := svc.setInt(api.KeyMaxSandboxes, 12); err != nil {
		t.Fatal(err)
	}
	if err := svc.setInt("bad-num", 0); err != nil {
		t.Fatal(err)
	}
	values, err := svc.store.ReadSettings(t.Context(), []string{api.KeyMaxSandboxes, "missing", "bad-num"})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := settingInt(values[api.KeyMaxSandboxes])
	if !ok || v != 12 {
		t.Fatalf("dbInt: %v %v", v, ok)
	}
	if v, ok := settingInt(values["missing"]); ok {
		t.Fatalf("missing key: %v", v)
	}
	if v, ok := settingInt(values["bad-num"]); !ok || v != 0 {
		t.Fatal("expected stored int")
	}
}

func TestSettingsServiceBrandUpdateFallbackAndValidation(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	svc := NewSettingsService(db, nil, func() *config.Config { return cfg })
	name, subtitle := "  Acme Flow  ", "  Clarify before coding  "
	if _, err := svc.UpdateWithBrand(nil, api.BrandPatch{
		ProductName: &name, HomeSubtitle: &subtitle,
	}); err != nil {
		t.Fatal(err)
	}
	if got := svc.Brand(); got.ProductName != "Acme Flow" || got.HomeSubtitle != "Clarify before coding" {
		t.Fatalf("brand: %+v", got)
	}

	blank := "　 "
	if _, err := svc.UpdateWithBrand(nil, api.BrandPatch{ProductName: &blank}); err != nil {
		t.Fatal(err)
	}
	if got := svc.Brand().ProductName; got != "" {
		t.Fatalf("blank product name should mean fallback, got %q", got)
	}

	tooLong := strings.Repeat("界", api.BrandProductNameMaxLength+1)
	before := svc.Brand()
	if _, err := svc.UpdateWithBrand(nil, api.BrandPatch{ProductName: &tooLong}); err == nil {
		t.Fatal("expected product name length error")
	}
	if got := svc.Brand(); got != before {
		t.Fatalf("invalid patch changed brand: before=%+v after=%+v", before, got)
	}
}

func (s *SettingsService) setInt(key string, v int) error {
	return s.store.SaveSetting(key, strconv.Itoa(v))
}

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}
