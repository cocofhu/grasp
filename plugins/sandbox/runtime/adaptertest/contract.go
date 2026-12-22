package adaptertest

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/runtime/api"
)

// Probe stands in for the existing execution provider during adapter tests.
type Probe struct {
	Backend api.Name
}

func RunContractTests(t *testing.T, newAdapter func() api.Adapter[*Probe]) {
	t.Helper()
	adapter := newAdapter()
	if adapter.Name == "" || adapter.Build == nil {
		t.Fatal("adapter needs its backend key and constructor")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	probe := &Probe{Backend: adapter.Name}
	calls := 0
	result := adapter.Build(ctx, func(gotCtx context.Context, backend api.Name) *Probe {
		calls++
		if gotCtx != ctx || backend != probe.Backend {
			t.Errorf("factory received backend %q and context unchanged = %v", backend, gotCtx == ctx)
		}
		return probe
	})
	if calls != 1 || result != probe {
		t.Fatalf("factory called %d times, retained provider = %v", calls, result == probe)
	}
}
