package gateway

import "testing"

func TestWithDefaultMemory(t *testing.T) {
	if got := withDefaultMemory(nil, 0); got != nil {
		t.Fatalf("no default configured: got %+v, want nil", got)
	}
	if got := withDefaultMemory(nil, 8192); got == nil || got.MemoryMB != 8192 {
		t.Fatalf("nil spec resources: got %+v", got)
	}

	in := &GWResources{CPUCores: 2, DiskGi: 40}
	got := withDefaultMemory(in, 8192)
	if got.MemoryMB != 8192 || got.CPUCores != 2 || got.DiskGi != 40 {
		t.Fatalf("partial resources: got %+v", got)
	}
	if in.MemoryMB != 0 {
		t.Fatalf("input mutated: %+v", in)
	}

	explicit := &GWResources{MemoryMB: 2048}
	if got := withDefaultMemory(explicit, 8192); got != explicit {
		t.Fatalf("explicit memory must win: got %+v", got)
	}
}
