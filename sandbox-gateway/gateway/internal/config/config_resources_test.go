package config

import (
	"testing"
)

func TestResolveResourcesDefaultsAndMax(t *testing.T) {
	d := ResourceDefaults{
		DefaultCPUCores: 2,
		DefaultMemoryMB: 4096,
		DefaultDiskGi:   25,
		MaxCPUCores:     8,
		MaxMemoryMB:     16384,
		MaxDiskGi:       500,
	}
	cpu, mem, disk, err := d.Resolve(0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if cpu != 2 || mem != 4096 || disk != 25 {
		t.Fatalf("defaults: got %v %v %v", cpu, mem, disk)
	}
	if _, _, _, err := d.Resolve(16, 0, 0); err == nil {
		t.Fatal("expected cpu max error")
	}
	if _, _, _, err := d.Resolve(2, 0, 600); err == nil {
		t.Fatal("expected disk max error")
	}
	if _, _, _, err := d.Resolve(2, 999999, 1); err == nil {
		t.Fatal("expected memory max error")
	}
	cpu, mem, disk, err = d.Resolve(4, 8192, 160)
	if err != nil {
		t.Fatal(err)
	}
	if cpu != 4 || mem != 8192 || disk != 160 {
		t.Fatalf("custom: got %v %v %v", cpu, mem, disk)
	}
}

func TestResolveRejectsNegatives(t *testing.T) {
	d := ResourceDefaults{}
	if _, _, _, err := d.Resolve(-1, 0, 0); err == nil {
		t.Fatal("negative cpu")
	}
	if _, _, _, err := d.Resolve(0, -1, 0); err == nil {
		t.Fatal("negative memory")
	}
	if _, _, _, err := d.Resolve(0, 0, -1); err == nil {
		t.Fatal("negative disk")
	}
}

func TestResolveEmptyDefaultsMeanUnlimited(t *testing.T) {
	d := ResourceDefaults{MaxCPUCores: 8, MaxMemoryMB: 16384, MaxDiskGi: 500}
	cpu, mem, disk, err := d.Resolve(0, 0, 0)
	if err != nil || cpu != 0 || mem != 0 || disk != 0 {
		t.Fatalf("empty defaults: got %v %v %v %v", cpu, mem, disk, err)
	}
	cpu, mem, _, err = d.Resolve(4, 0, 0)
	if err != nil || cpu != 4 || mem != 0 {
		t.Fatalf("explicit cpu with unlimited memory: got %v %v %v", cpu, mem, err)
	}
	if _, _, _, err := d.Resolve(16, 0, 0); err == nil {
		t.Fatal("explicit request must still respect max")
	}
}

func TestValidateSavedKeepsCreationDefaultsSeparateFromLimits(t *testing.T) {
	policy := ResourcePolicy{Defaults: ResourceDefaults{
		DefaultCPUCores: 2, DefaultMemoryMB: 4096, DefaultDiskGi: 25,
	}}
	if err := policy.ValidateSaved("image", 0, 0, 0); err != nil {
		t.Fatalf("a changed default cannot override a saved unlimited value: %v", err)
	}
	cpu, mem, disk, err := policy.Resolve("image", 0, 0, 0)
	if err != nil || cpu != 2 || mem != 4096 || disk != 25 {
		t.Fatalf("validation changed the next creation defaults: %v %v %v %v", cpu, mem, disk, err)
	}
	policy.Defaults.MaxCPUCores = 4
	policy.Defaults.MaxMemoryMB = 8192
	policy.Defaults.MaxDiskGi = 50
	if err := policy.ValidateSaved("image", 4, 8192, 50); err != nil {
		t.Fatalf("limits equal to current caps must be accepted: %v", err)
	}
	for _, tc := range []struct {
		name      string
		cpu       float64
		mem, disk int64
	}{
		{"unlimited CPU", 0, 1024, 5},
		{"unlimited memory", 1, 0, 5},
		{"unlimited disk", 1, 1024, 0},
		{"lowered CPU cap", 5, 1024, 5},
		{"lowered memory cap", 1, 8193, 5},
		{"lowered disk cap", 1, 1024, 51},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := policy.ValidateSaved("image", tc.cpu, tc.mem, tc.disk); err == nil {
				t.Fatal("restored a workload outside the current policy")
			}
		})
	}
}

func TestValidateSavedRequiresExactTemplateResources(t *testing.T) {
	policy := ResourcePolicy{Templates: map[string]E2BTemplateConfig{
		"standard": {TemplateID: "standard-id", CPUCores: 2, MemoryMB: 3072, DiskGi: 20},
	}}
	if err := policy.ValidateSaved("standard", 2, 3072, 20); err != nil {
		t.Fatal(err)
	}
	if err := policy.ValidateSaved("standard", 0, 3072, 20); err == nil {
		t.Fatal("replaced an unlimited CPU value with a template default")
	}
	if err := policy.ValidateSaved("standard", 2, 4096, 20); err == nil {
		t.Fatal("restored a workload with a different memory allocation")
	}
	if err := policy.ValidateSaved("retired", 2, 3072, 20); err == nil {
		t.Fatal("restored a missing template")
	}
}
