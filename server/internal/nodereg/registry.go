// Package nodereg is the single source of truth for workflow node types and
// the product schemas Agents write: how each node type executes, how each
// product renders, and which products carry a pass/fail verdict.
package nodereg

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ExecKind selects the engine executor for a node type.
type ExecKind int

const (
	ExecInput ExecKind = iota
	ExecOutput
	ExecSetVar
	ExecBranch
	ExecAgent
	ExecHumanGate
)

// Spec describes one workflow node type.
type Spec struct {
	Type models.NodeType `json:"type"`
	Exec ExecKind        `json:"-"`
}

var specs = []Spec{
	{Type: models.NodeTypeInput, Exec: ExecInput},
	{Type: models.NodeTypeOutput, Exec: ExecOutput},
	{Type: models.NodeTypeSetVar, Exec: ExecSetVar},
	{Type: models.NodeTypeBranch, Exec: ExecBranch},
	{Type: models.NodeTypeAgent, Exec: ExecAgent},
	{Type: models.NodeTypeHumanGate, Exec: ExecHumanGate},
}

// Get returns the spec for a node type.
func Get(nodeType models.NodeType) (Spec, bool) {
	for _, s := range specs {
		if s.Type == nodeType {
			return s, true
		}
	}
	return Spec{}, false
}

// Specs returns every node type in palette order.
func Specs() []Spec {
	return append([]Spec(nil), specs...)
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
