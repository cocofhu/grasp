package resident

import (
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestPreparedExecutionReportsPreparedPrimary(t *testing.T) {
	s := &Service{live: map[uint]*liveSandbox{41: {
		prepared: &sandboxapi.PreparedLaunch{
			Backend: clicatalog.BackendCodex,
			Spec:    sandbox.Spec{Env: map[string]string{envauth.EnvACPBridgeModel: "actual-applied-primary"}},
		},
	}}}
	if got, ok := s.PreparedExecution(41, ""); !ok || got.Backend != clicatalog.BackendCodex || got.ModelID != "actual-applied-primary" {
		t.Fatalf("prepared route snapshot = %+v, present = %t", got, ok)
	}
	if got, ok := s.PreparedExecution(41, "selected-aux"); !ok || got.ModelID != "selected-aux" {
		t.Fatalf("explicitly selected route snapshot = %+v, present = %t", got, ok)
	}
}
