package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/nodetype"
)

// Name is the named type stored in workflow graphs.
type Name = nodetype.Name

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
	Type Name     `json:"type"`
	Exec ExecKind `json:"-"`
}

// Provider binds a node specification to its executor.
type Provider struct {
	Spec    Spec
	Execute func(context.Context, Visit)
}

// Registry keeps the providers in the order used by the node palette.
type Registry struct {
	providers []Provider
}

func (r *Registry) Register(provider Provider) {
	if _, exists := r.Lookup(provider.Spec.Type); exists {
		panic("duplicate node type: " + string(provider.Spec.Type))
	}
	r.providers = append(r.providers, provider)
}

func (r *Registry) Lookup(name Name) (Provider, bool) {
	for _, provider := range r.providers {
		if provider.Spec.Type == name {
			return provider, true
		}
	}
	return Provider{}, false
}

func (r *Registry) Specs() []Spec {
	out := make([]Spec, 0, len(r.providers))
	for _, provider := range r.providers {
		out = append(out, provider.Spec)
	}
	return out
}
