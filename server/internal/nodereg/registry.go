// Package nodereg is the single source of truth for workflow node types and
// the product schemas Agents write: how each node type executes, how each
// product renders, and which products carry a pass/fail verdict.
package nodereg

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

type ExecKind = api.ExecKind

const (
	ExecInput     = api.ExecInput
	ExecOutput    = api.ExecOutput
	ExecSetVar    = api.ExecSetVar
	ExecBranch    = api.ExecBranch
	ExecAgent     = api.ExecAgent
	ExecHumanGate = api.ExecHumanGate
)

type Spec = api.Spec

// Get returns the spec for a node type.
func Get(nodeType models.NodeType) (Spec, bool) {
	provider, ok := Lookup(nodeType)
	return provider.Spec, ok
}

// Specs returns every node type in palette order.
func Specs() []Spec {
	return builtins.Specs()
}

// ValidateNodeTypes reports the first node whose type is not supported.
func ValidateNodeTypes(g *models.Graph) error {
	if g == nil {
		return nil
	}
	for _, n := range g.Nodes {
		if _, ok := Get(n.Type); !ok {
			return prompts.NewError(prompts.GraphUnknownNodeType, prompts.Args{"Type": n.Type})
		}
	}
	return nil
}
