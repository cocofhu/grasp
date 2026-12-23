package previewexpose

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

func TestRegisterRejectsInvalidExposure(t *testing.T) {
	if _, err := Register(registry.Env{}, Inputs{}); err == nil {
		t.Fatal("accepted missing configuration")
	}
	cfg := &settings.PolicyOptions{}
	cfg.GlobalStrategy = "direct"
	if _, err := Register(registry.Env{}, Inputs{Config: cfg}); err == nil {
		t.Fatal("invalid strategy")
	}
}
