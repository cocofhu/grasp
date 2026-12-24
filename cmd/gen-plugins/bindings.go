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

// During indexing only providers that share a scope can collide. During
// injection a private bootstrap field is visible only to its recipient.
func (set providers) find(in field, recipient string) *provider {
	for i, src := range set {
		out := src.output
		if out.group != "" || in.group != "" {
			continue
		}
		if out.recipient != "" && recipient != "" && out.recipient != recipient {
			continue
		}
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
		if out.group != "" {
			for _, prev := range *set {
				if prev.owner == owner && out.group == prev.output.group {
					return fmt.Errorf("duplicate group %q contribution by %s: %s and %s", out.group, owner, prev.output.path, out.path)
				}
			}
		} else if prev := set.find(out, out.recipient); prev != nil {
			return fmt.Errorf("duplicate providers %s and %s for %s %q", prev.output.path, out.path, out.typ, out.capability)
		}
		*set = append(*set, provider{owner, out, expr + "." + out.name})
	}
	return nil
}

// Each phase inherits all earlier outputs. Only the service that owns a
// startup option may see it, even when another phase requests the same type.
type bindings struct {
	early, runtime, late providers
	deps                 map[string][]string
	groups               []providers
}

func (plan *featurePlan) bind() error {
	plugins := plan.order
	b := bindings{deps: map[string][]string{}}
	if err := b.index(plan); err != nil {
		return err
	}
	for _, decl := range plugins {
		id := decl.Name
		if e := plan.services[id]; e != nil {
			if err := b.connectService(id, e, b.late[len(b.early):]); err != nil {
				return err
			}
		}
		if e := plan.runtime[id]; e != nil {
			if err := b.connect(id, e, b.runtime, b.late[len(b.runtime):], false); err != nil {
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
	if err != nil {
		return err
	}
	if err := checkRegistrationOrder(plan.order); err != nil {
		return err
	}
	// The typed edges can reorder contributors within a phase. Constructor,
	// part and late consumers must all observe that same final order.
	b.deps = nil
	if err := plan.bindAdapters(&b); err != nil {
		return err
	}
	plan.orderGroups(b.groups)
	return nil
}

func (plan *featurePlan) orderGroups(groups []providers) {
	position := make(map[string]int, len(plan.order))
	for _, phase := range []map[string]*entry{plan.services, plan.runtime, plan.selected} {
		for _, p := range plan.order {
			if phase[p.Name] != nil {
				position[p.Name] = len(position) + 1
			}
		}
	}
	for _, group := range groups {
		slices.SortStableFunc(group, func(a, b provider) int {
			return position[a.owner] - position[b.owner]
		})
	}
}

// Requires and selected optional capabilities are construction edges even
// when a constructor takes no argument. An import only selects source code.
func checkRegistrationOrder(plugins []buildmanifest.Plugin) error {
	owners := make(map[string]buildmanifest.Plugin)
	fields := make(map[string]string)
	for _, p := range plugins {
		if !p.Server {
			continue
		}
		if !p.Extension {
			name := serviceName(p.Name)
			if old, exists := fields[name]; exists {
				return fmt.Errorf("plugins %s and %s generate the same field %s", old, p.Name, name)
			}
			fields[name] = p.Name
		}
		for _, capability := range p.Exports {
			owners[capability] = p
		}
		for _, capability := range slices.Concat(p.Requires, p.Optional) {
			owner, ok := owners[capability]
			if ok && (p.Service && !owner.Service || !p.Extension && owner.Extension) {
				return fmt.Errorf("plugin %s needs %q from %s in a later registration phase", p.Name, capability, owner.Name)
			}
		}
	}
	return nil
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
		if in.group != "" {
			if err := b.collect(id, &e.inputs[i], available, later); err != nil {
				return err
			}
			continue
		}
		src := available.find(in, id)
		if src == nil {
			if future := later.find(in, id); future != nil {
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
		if b.deps != nil && id != "" && src.owner != "" {
			b.deps[id] = append(b.deps[id], src.owner)
		}
		e.inputs[i].expr = src.expr
		e.inputs[i].bindingOwner = src.owner
	}
	return nil
}

// Collection entries follow phase and resolved manifest order. A partial
// group is never silently injected when another selected owner starts later.
func (b *bindings) collect(id string, in *field, available, later providers) error {
	elem := in.typ.Underlying().(*types.Slice).Elem()
	for _, src := range later {
		if src.output.group == in.group {
			return fmt.Errorf("%s: group %q cannot depend on later output %s, use Connect", in.path, in.group, src.output.path)
		}
	}
	for _, src := range available {
		if src.output.group != in.group {
			continue
		}
		if !types.AssignableTo(src.output.typ, elem) {
			return fmt.Errorf("%s: group %q needs %s, but %s supplies %s", in.path, in.group, elem, src.output.path, src.output.typ)
		}
		if b.deps != nil {
			b.deps[id] = append(b.deps[id], src.owner)
		}
		in.items = append(in.items, src)
	}
	if len(in.items) > 1 {
		b.groups = append(b.groups, in.items)
	}
	return nil
}

func (b *bindings) index(p *featurePlan) error {
	if err := b.early.add("", "boot", p.bootstrap); err != nil {
		return err
	}
	for _, decl := range p.order {
		id := decl.Name
		if e := p.services[id]; e != nil {
			if err := b.early.add(id, "out."+serviceName(id), e.outputs); err != nil {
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
	b.late = slices.Clone(b.runtime)
	for _, decl := range p.order {
		id := decl.Name
		if e := p.selected[id]; e != nil {
			if err := b.late.add(id, e.alias+"Out", e.outputs); err != nil {
				return err
			}
		}
	}
	return nil
}
