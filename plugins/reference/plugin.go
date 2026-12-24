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
	ReadHelp   api.ReadHelp
	References chatref.ReferenceService
}

// Register preserves the selected parts' ordering for shared search lanes.
func Register(_ registry.Env, in Inputs) (Outputs, error) {
	m, err := newModule(in.Sources)
	if err != nil {
		return Outputs{}, err
	}
	out := Outputs{References: m}
	for _, src := range in.Sources {
		if src.Help.String() != "" {
			out.ReadHelp.Notes = append(out.ReadHelp.Notes, src.Help)
		}
	}
	return out, nil
}
