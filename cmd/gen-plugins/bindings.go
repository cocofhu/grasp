package main

import (
	"fmt"
	"go/types"
	"slices"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

type provider struct {
	owner  string
	output field
	expr   string
}

type providers []provider

func (set providers) find(in field) *provider {
	for i, src := range set {
		out := src.output
		if in.capability != "" || out.capability != "" {
			if in.capability == out.capability {
				return &set[i]
			}
		} else if types.Identical(in.typ, out.typ) {
			return &set[i]
		}
	}
	return nil
}

func (set *providers) add(owner, expr string, fields []field) error {
	for _, out := range fields {
		if prev := set.find(out); prev != nil {
			return fmt.Errorf("duplicate providers %s and %s for %s %q", prev.output.path, out.path, out.typ, out.capability)
		}
		*set = append(*set, provider{owner, out, expr + "." + out.name})
	}
	return nil
}

// The project boundary adapts running services to feature inputs. A service
// constructor cannot consume the project boundary or a late feature result.
type bindings struct {
	early, runtime, late providers
	deps                 map[string][]string
}

func (plan *featurePlan) bind() error {
	plugins := plan.order
	b := bindings{deps: map[string][]string{}}
	if err := b.index(plan); err != nil {
		return err
	}
	if err := b.connect("", plan.core, b.late, nil, false); err != nil {
		return err
	}
	later := slices.Concat(b.runtime, b.late)
	for _, decl := range plugins {
		id := decl.Name
		if e := plan.services[id]; e != nil {
			if err := b.connectService(id, e, later); err != nil {
				return err
			}
		}
		if e := plan.runtime[id]; e != nil {
			if err := b.connect(id, e, b.runtime, b.late, false); err != nil {
				return err
			}
		}
		if e := plan.selected[id]; e != nil {
			if err := b.connect(id, e, b.late, nil, true); err != nil {
				return err
			}
			for _, part := range e.parts {
				if err := b.connect(id, part, b.late, nil, false); err != nil {
					return err
				}
			}
		}
	}
	var err error
	plan.order, err = buildmanifest.OrderWithBindings(plugins, b.deps)
	return err
}

// Host options belong to exactly one service. Never add them to the
// shared provider set, even when two plugins use the same Go type.
func (b *bindings) connectService(id string, e *entry, later providers) error {
	available := slices.Clone(b.early)
	if err := available.add("", "in", e.options); err != nil {
		return err
	}
	if err := b.connect(id, e, available, later, false); err != nil {
		return err
	}
	for _, option := range e.options {
		if !slices.ContainsFunc(e.inputs, func(in field) bool { return in.expr == "in."+option.name }) {
			return fmt.Errorf("%s: declared Options missing from Inputs", e.path)
		}
	}
	return nil
}

func (b *bindings) connect(id string, e *entry, available, later providers, allowParts bool) error {
	for i, in := range e.inputs {
		if in.parts {
			if !allowParts {
				return fmt.Errorf("%s: only feature roots accept parts", in.path)
			}
			continue
		}
		src := available.find(in)
		if src == nil {
			if future := later.find(in); future != nil {
				return fmt.Errorf("%s: service cannot depend on later output %s", in.path, future.output.path)
			}
			if !in.optional {
				return fmt.Errorf("%s: missing provider for %s %q", in.path, in.typ, in.capability)
			}
			e.inputs[i].expr = "nil"
			continue
		}
		if !types.AssignableTo(src.output.typ, in.typ) {
			return fmt.Errorf("%s needs %s, but %s supplies %s", in.path, in.typ, src.output.path, src.output.typ)
		}
		if id != "" && src.owner != "" {
			b.deps[id] = append(b.deps[id], src.owner)
		}
		e.inputs[i].expr = src.expr
	}
	return nil
}

func (b *bindings) index(p *featurePlan) error {
	if err := b.early.add("", "boot", p.bootstrap); err != nil {
		return err
	}
	if err := b.late.add("", "core", p.core.outputs); err != nil {
		return err
	}
	for _, decl := range p.order {
		id := decl.Name
		if e := p.services[id]; e != nil {
			if err := b.early.add(id, "out."+serviceName(id), e.outputs); err != nil {
				return err
			}
		}
		if e := p.selected[id]; e != nil {
			if err := b.late.add(id, e.alias+"Out", e.outputs); err != nil {
				return err
			}
		}
	}
	b.runtime = slices.Clone(b.early)
	for _, decl := range p.order {
		if e := p.runtime[decl.Name]; e != nil {
			if err := b.runtime.add(decl.Name, "result."+serviceName(decl.Name), e.outputs); err != nil {
				return err
			}
		}
	}
	return nil
}
