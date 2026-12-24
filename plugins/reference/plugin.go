package reference

import (
	"errors"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type Project interface {
	ReferenceScopes() chatref.ReferenceScopes
}

type Inputs struct {
	Project Project            `cap:"agent-loop.project"`
	Sources []api.Contribution `parts:"true"`
}

type Outputs struct {
	Search     chatref.ReferenceSearcher
	ReadHelp   referencemsg.ReadHelp
	References chatref.ReferenceService
}

// Register preserves the selected parts' ordering for shared search lanes.
func Register(_ registry.Env, in Inputs) (Outputs, error) {
	m, err := newModule(in.Sources)
	if err != nil {
		return Outputs{}, err
	}
	if registry.IsNil(in.Project) {
		return Outputs{}, errors.New("missing reference project")
	}
	m.scopes = in.Project.ReferenceScopes()
	if registry.IsNil(m.scopes) {
		return Outputs{}, errors.New("missing reference scopes")
	}
	out := Outputs{References: m, Search: m, ReadHelp: referencemsg.ReadHelp{}}
	for _, src := range in.Sources {
		if src.Help.String() != "" {
			out.ReadHelp = append(out.ReadHelp, src.Help)
		}
	}
	return out, nil
}
