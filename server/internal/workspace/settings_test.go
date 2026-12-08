package workspace

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspace/api"
)

type fakeConc struct {
	max int
	ar  int
}

func (f *fakeConc) SetMaxConcurrent(n int) { f.max = n }
func (f *fakeConc) SetAutoRetryMax(n int)  { f.ar = n }

type fakeSbxTuner struct {
	idleTTL time.Duration
	max     int
}

func (f *fakeSbxTuner) SetIdleTTL(ttl time.Duration) { f.idleTTL = ttl }
func (f *fakeSbxTuner) SetMaxSandboxes(n int)        { f.max = n }

func TestSettingsServiceEffectiveAndUpdate(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Engine:  config.EngineConfig{NodeAutoRetryMax: 2},
		Sandbox: config.SandboxConfig{IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 1200},
	}
	config.StoreConfig(cfg)
	conc := &fakeConc{}
	sbx := &fakeSbxTuner{}
	svc := NewSettingsService(db, conc, sbx, config.GetConfig)

	items := svc.Effective()
	if len(items) != 5 {
		t.Fatalf("items: %d", len(items))
	}
	updated, err := svc.UpdateWithBrand(map[string]int{
		api.KeySandboxIdleTTLMin: 45,
		api.KeyMaxSandboxes:      8,
		api.KeyNodeAutoRetryMax:  3,
		api.KeySandboxMemoryMB:   12288,
		api.KeyAgentIdleMin:      30,
	}, api.BrandPatch{})

	if err != nil {
		t.Fatal(err)
	}
	if len(updated) != 5 {
		t.Fatalf("updated: %d", len(updated))
	}
	if conc.max != 8 || conc.ar != 3 || sbx.max != 8 || sbx.idleTTL != 45*time.Minute {
		t.Fatalf("apply: conc=%+v sbx=%+v", conc, sbx)
	}
	if got := sandbox.DefaultMemoryMB(); got != 12288 {
		t.Fatalf("sandbox memory default: got %d, want 12288", got)
	}
	if got := sandbox.AgentIdleTimeout(); got != 30*time.Minute {
		t.Fatalf("agent idle: got %s, want 30m", got)
	}
	late := NewSettingsService(db, nil, nil, config.GetConfig)
	if got := late.Value(api.KeyMaxSandboxes); got != 8 {
		t.Fatalf("value before bind: %d", got)
	}
	lateConc, lateSbx := &fakeConc{}, &fakeSbxTuner{}
	late.Bind(lateConc, lateSbx)
	if lateConc.max != 8 || lateSbx.max != 8 || lateSbx.idleTTL != 45*time.Minute {
		t.Fatalf("bind: conc=%+v sbx=%+v", lateConc, lateSbx)
	}
	svc.apply()
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeyAgentIdleMin: 121}, api.BrandPatch{}); !hasCode(err, apperr.SettingAboveMax) || err.(*apperr.Error).Params["max"] != 120 {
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
	if sandbox.DefaultMemoryMB() != 0 {
		t.Fatal("saved zero did not clear the memory override on update and restart")
	}

}

func TestSettingsServiceEnvLocked(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(&config.Config{Engine: config.EngineConfig{NodeAutoRetryMax: 5}})
	t.Setenv("GRASP_NODE_AUTO_RETRY", "5")
	conc := &fakeConc{}
	svc := NewSettingsService(db, conc, nil, config.GetConfig)
	items := svc.Effective()
	var locked bool
	for _, it := range items {
		if it.Key == api.KeyNodeAutoRetryMax {
			locked = it.Locked
			if it.Source != "env" {
				t.Fatalf("env item: %+v", it)
			}
		}
	}
	if !locked {
		t.Fatal("expected env locked")
	}
	if _, err := svc.UpdateWithBrand(map[string]int{api.KeyNodeAutoRetryMax: 1}, api.BrandPatch{}); err != nil {
		t.Fatal(err)
	}
	if conc.ar != 5 {
		t.Fatalf("apply should keep env value, got %d", conc.ar)
	}
}

func TestSettingsServiceAgentIdleFromConfigKeepsSeconds(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(&config.Config{Sandbox: config.SandboxConfig{ChatIdleTimeoutSeconds: 90}})
	t.Setenv("GRASP_CHAT_IDLE_SEC", "90")
	svc := NewSettingsService(db, nil, nil, config.GetConfig)
	for _, it := range svc.Effective() {
		if it.Key == api.KeyAgentIdleMin && (it.Value != 2 || !it.Locked || it.Max != 120) {
			t.Fatalf("idle item: %+v", it)
		}
	}
	svc.apply()
	if got := sandbox.AgentIdleTimeout(); got != 90*time.Second {
		t.Fatalf("agent idle: got %s, want 90s", got)
	}
}

func TestSettingsServiceReadsLiveConfig(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_CHAT_IDLE_SEC", "")
	previousIdle, previousMemory := sandbox.AgentIdleTimeout(), sandbox.DefaultMemoryMB()
	t.Cleanup(func() {
		sandbox.SetAgentIdleTimeout(previousIdle)
		sandbox.SetDefaultMemoryMB(previousMemory)
	})

	current := &config.Config{Sandbox: config.SandboxConfig{ChatIdleTimeoutSeconds: 90}}
	svc := NewSettingsService(db, nil, nil, func() *config.Config { return current })
	if got := svc.Value(api.KeyAgentIdleMin); got != 2 {
		t.Fatalf("initial agent idle: got %d minutes, want 2", got)
	}
	current = &config.Config{Sandbox: config.SandboxConfig{ChatIdleTimeoutSeconds: 137}}
	if got := svc.Value(api.KeyAgentIdleMin); got != 3 {
		t.Fatalf("reloaded agent idle: got %d minutes, want 3", got)
	}
	svc.apply()
	if got := sandbox.AgentIdleTimeout(); got != 137*time.Second {
		t.Fatalf("applied agent idle: got %s, want 137s", got)
	}
}

func TestSettingsServiceDBOverride(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(&config.Config{Sandbox: config.SandboxConfig{MaxSandboxes: 5}})
	svc := NewSettingsService(db, nil, nil, config.GetConfig)
	if err := svc.setInt(api.KeyMaxSandboxes, 12); err != nil {
		t.Fatal(err)
	}
	v, ok := svc.dbInt(api.KeyMaxSandboxes)
	if !ok || v != 12 {
		t.Fatalf("dbInt: %v %v", v, ok)
	}
	if v, ok := svc.dbInt("missing"); ok {
		t.Fatalf("missing key: %v", v)
	}
	if err := svc.setInt("bad-num", 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.dbInt("bad-num"); !ok {
		t.Fatal("expected stored int")
	}
}

func TestSettingsServiceBrandUpdateFallbackAndValidation(t *testing.T) {
	db, err := databasetest.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	config.StoreConfig(&config.Config{})
	svc := NewSettingsService(db, nil, nil, config.GetConfig)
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
