package installation

import (
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

func TestSettingsServiceDisplaysStartupValues(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	cfg := config.Config{IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 90}
	first := NewSettingsService(db, cfg)
	cfg.MaxSandboxes = 30
	second := NewSettingsService(db, cfg)
	name := "Studio"
	if err := first.UpdateBrand(api.BrandPatch{ProductName: &name}); err != nil {
		t.Fatal(err)
	}
	for service, limit := range map[*SettingsService]int{first: 15, second: 30} {
		got, err := service.Read()
		if err != nil {
			t.Fatal(err)
		}
		expected := []api.SettingItem{
			{Key: api.KeyMaxSandboxes, Value: limit},
			{Key: api.KeySandboxMemoryMB, Value: 8192},
			{Key: api.KeySandboxIdleTTLMin, Value: 60},
			{Key: api.KeyAgentIdleMin, Value: 2},
		}
		if !slices.Equal(got.Items, expected) || got.Brand.ProductName != name {
			t.Fatalf("wrong replica settings: %+v", got)
		}
	}
}

func TestBrandUpdates(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := NewSettingsService(db, config.Config{})
	name, subtitle := "  Acme Flow  ", "  Clarify before coding  "
	if err := svc.UpdateBrand(api.BrandPatch{ProductName: &name, HomeSubtitle: &subtitle}); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Read(); err != nil || got.Brand.ProductName != "Acme Flow" || got.Brand.HomeSubtitle != "Clarify before coding" {
		t.Fatalf("brand: %+v, %v", got, err)
	}

	blank := "　 "
	if err := svc.UpdateBrand(api.BrandPatch{ProductName: &blank}); err != nil {
		t.Fatal(err)
	}
	tooLong := strings.Repeat("界", api.BrandProductNameMaxLength+1)
	if err := svc.UpdateBrand(api.BrandPatch{ProductName: &tooLong}); err == nil {
		t.Fatal("expected product name length error")
	}
	if got, err := svc.Read(); err != nil || got.Brand.ProductName != "" || got.Brand.HomeSubtitle != "Clarify before coding" {
		t.Fatalf("partial patch changed the wrong fields: %+v, %v", got, err)
	}
	if err := db.Migrator().DropTable(&installationschema.Setting{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Read(); err == nil {
		t.Fatal("brand read hid a storage failure")
	}
}
