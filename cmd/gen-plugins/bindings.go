package main

import (
	"fmt"
	"go/types"

	"golang.org/x/tools/go/packages"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Services may add typed capabilities alongside their existing constructor
// arguments. A service owns its resources even when publishing a narrow view.
func readService(pkg *packages.Package, alias string) (*entry, error) {
	e := &entry{path: pkg.PkgPath, alias: alias}
	scope := pkg.Types.Scope()
	if input := scope.Lookup("Inputs"); input != nil {
		fields, err := readFields(pkg, "Inputs")
		if err != nil {
			return nil, err
		}
		constructor, ok := scope.Lookup("New").(*types.Func)
		if !ok || !takesInputs(constructor.Signature(), input.Type()) {
			return nil, fmt.Errorf("%s.New must take Inputs as its last parameter", pkg.PkgPath)
		}
		e.inputs = fields
		e.hasInputs = true
	}
	if output := scope.Lookup("Outputs"); output != nil {
		fields, err := readFields(pkg, "Outputs")
		if err != nil {
			return nil, err
		}
		service := scope.Lookup("Service")
		if service == nil || !returnsOutputs(service.Type(), output.Type()) {
			return nil, fmt.Errorf("%s: expected func (*Service) Outputs() Outputs", pkg.PkgPath)
		}
		e.outputs = fields
	}
	return e, nil
}

func takesInputs(sig *types.Signature, input types.Type) bool {
	params := sig.Params()
	return !sig.Variadic() && params.Len() > 0 && types.Identical(params.At(params.Len()-1).Type(), input)
}

func returnsOutputs(service, output types.Type) bool {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(service), false, nil, "Outputs")
	fn, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	sig := fn.Signature()
	return sig.Params().Len() == 0 && sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), output)
}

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
	early, late providers
	deps        map[string][]string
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
	for _, decl := range plugins {
		id := decl.Name
		if e := plan.services[id]; e != nil {
			if err := b.connect(id, e, b.early, b.late, false); err != nil {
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
	if err := b.late.add("", "core", p.core.outputs); err != nil {
		return err
	}
	for _, decl := range p.order {
		id := decl.Name
		if e := p.services[id]; e != nil {
			if err := b.early.add(id, "out."+serviceName(id)+"Outputs", e.outputs); err != nil {
				return err
			}
		}
		if e := p.selected[id]; e != nil {
			if err := b.late.add(id, e.alias+"Out", e.outputs); err != nil {
				return err
			}
		}
	}
	return nil
}
