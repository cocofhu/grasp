package reference

import (
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

type Inputs struct {
	Sources []api.Contribution `parts:"true"`
}

type Outputs struct {
	References chatref.ReferenceService
}

// Register preserves the selected parts' ordering for shared search lanes.
func Register(env registry.Env, in Inputs) (Outputs, error) {
	m, err := newModule(in.Sources)
	if err != nil {
		return Outputs{}, err
	}
	return Outputs{References: m}, chatref.ReferenceProvider.Publish(env, m)
}
