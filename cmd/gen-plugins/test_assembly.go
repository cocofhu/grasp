package main

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strings"
)

// The isolated project harness never starts node plugins. Importing them
// would introduce cycles in the tests of those same plugins. Every node
// substitute has the type of its consumer, including private interfaces.
func (plan featurePlan) testAssembly(body *strings.Builder) *featurePlan {
	plan.selected = maps.Clone(plan.selected)
	plan.runtime = maps.Clone(plan.runtime)
	// Only the selected service may be named by the generated test root.
	// Session tests still exercise the durable queue in smaller products.
	if plan.services["conversation"] != nil {
		body.WriteString("func openWakeups(n wakeupNode) (wakeupService,error) {\n")
		if provider := plan.services["redis"]; provider != nil {
			fmt.Fprintf(body, "return %s.New(n.ctx, n.url, n)\n", provider.alias)
		} else {
			body.WriteString("return nil,nil\n")
		}
		body.WriteString("}\n")
	}
	var nodes testNodes
	for _, p := range plan.order {
		if e := plan.selected[p.Name]; e != nil {
			clone := plan.testInputs(&nodes, *e, "For_"+e.alias, e.alias+".Inputs")
			if e.connect != nil {
				clone.connect = plan.testInputs(&nodes, *e.connect, "Bindings_"+e.alias, e.alias+".Bindings")
			}
			clone.parts = slices.Clone(e.parts)
			for i, part := range clone.parts {
				clone.parts[i] = plan.testInputs(&nodes, *part, "For_"+part.alias, part.alias+".Inputs")
			}
			plan.selected[p.Name] = clone
		}
	}
	if loop := plan.runtime["agent-loop"]; loop != nil && loop.connect != nil {
		copyLoop := *loop
		copyLoop.connect = plan.testInputs(&nodes, *loop.connect, "AgentLoop", "Bindings")
		plan.runtime["agent-loop"] = &copyLoop
	}
	fmt.Fprintf(body, "type NodeInputs struct {\n%s}\n", nodes.fields.String())
	if nodes.defaults.Len() > 0 {
		fmt.Fprintln(body, "func setNodeDefault[T any](dst *T, value any){ if v,ok := value.(T); ok { *dst = v } }")
	}
	fmt.Fprintf(body, "func (n *NodeInputs) applyDefaults(capability string, value any) {\n%s}\n", nodes.defaults.String())
	fmt.Fprintf(body, "func (n *NodeInputs) validate() error {\n%sreturn nil\n}\n", nodes.checks.String())
	return &plan
}

type testNodes struct {
	fields, defaults, checks strings.Builder
}

func (plan featurePlan) testInputs(nodes *testNodes, e entry, key, typ string) *entry {
	e.inputs = slices.Clone(e.inputs)
	declared := false
	for i, in := range e.inputs {
		path := key + "." + in.name
		expr := "result.inputs." + path
		switch {
		case plan.runtime[in.bindingOwner] != nil:
			nodes.single(path, in)
		case in.group != "":
			first := slices.IndexFunc(in.items, func(p provider) bool { return plan.runtime[p.owner] != nil })
			if first < 0 {
				continue
			}
			nodes.group(path, in)
			expr = plan.testGroup(in, typ, expr, first)
		default:
			continue
		}
		if !declared {
			fmt.Fprintf(&nodes.fields, "%s %s\n", key, typ)
			declared = true
		}
		e.inputs[i].expr = expr
		e.inputs[i].group = ""
	}
	return &e
}

// A shared substitute must match both the capability and the consumer type.
// An explicit consumer override always takes precedence.
func (nodes *testNodes) single(path string, in field) {
	if !nullable(in.typ) || in.optional {
		return
	}
	if in.capability != "" {
		fmt.Fprintf(&nodes.defaults, "if capability==%q && n.%s==nil{setNodeDefault(&n.%s,value)}\n", in.capability, path, path)
	}
	contract, _, _ := strings.Cut(in.path, " (")
	fmt.Fprintf(&nodes.checks, "if registry.IsNil(n.%s){return fmt.Errorf(%q)}\n", path, "missing NodeInputs."+path+" for "+contract)
}

func (nodes *testNodes) group(path string, in field) {
	if nullable(in.typ.Underlying().(*types.Slice).Elem()) {
		contract, _, _ := strings.Cut(in.path, " (")
		fmt.Fprintf(&nodes.checks, "for i,v:=range n.%s{if registry.IsNil(v){return fmt.Errorf(%q,i)}}\n", path, "nil NodeInputs."+path+"[%d] for "+contract)
	}
}

func (plan featurePlan) testGroup(in field, typ, expr string, first int) string {
	// The provider index orders services, node outputs and features in blocks.
	end := first + 1
	for end < len(in.items) && plan.runtime[in.items[end].owner] != nil {
		end++
	}
	initial := appendValues(typ+"{}."+in.name, in.items[:first])
	injected := "append(" + initial + ", " + expr + "...)"
	return appendValues(injected, in.items[end:])
}

// Project extensions run their real Connect methods. The harness substitutes
// node outputs and captures the bindings for the absent Agent Loop.
func (plan *featurePlan) renderTestConnections(body *strings.Builder) {
	for _, p := range plan.order {
		if e := plan.selected[p.Name]; e != nil {
			e.renderConnect(body, p.Name, e.alias+"Out")
		}
	}
	if loop := plan.runtime["agent-loop"]; loop != nil && loop.connect != nil {
		fmt.Fprintf(body, "result.bind(Bindings{%s})\n", loop.connect.argumentsFor("Bindings"))
	}
}
