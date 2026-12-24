package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The isolated project harness never starts node plugins. Importing them
// would introduce cycles in the tests of those same plugins. Let the fixture
// supply only the node portion of a collection, typed by its consumer.
func (plan featurePlan) testAssembly(body *strings.Builder) *featurePlan {
	plan.selected = maps.Clone(plan.selected)
	plan.runtime = maps.Clone(plan.runtime)
	body.WriteString("type NodeGroups struct {\n")
	for _, p := range plan.order {
		if e := plan.selected[p.Name]; e != nil {
			clone := plan.testInputs(body, *e, "For_"+e.alias, e.alias+".Inputs")
			clone.parts = slices.Clone(e.parts)
			for i, part := range clone.parts {
				clone.parts[i] = plan.testInputs(body, *part, "For_"+part.alias, part.alias+".Inputs")
			}
			plan.selected[p.Name] = clone
		}
	}
	if loop := plan.runtime["agent-loop"]; loop != nil && loop.connect != nil {
		copyLoop := *loop
		copyLoop.connect = plan.testInputs(body, *loop.connect, "AgentLoop", "Bindings")
		plan.runtime["agent-loop"] = &copyLoop
	}
	body.WriteString("}\n")
	return &plan
}

func (plan featurePlan) testInputs(body *strings.Builder, e entry, key, typ string) *entry {
	e.inputs = slices.Clone(e.inputs)
	declared := false
	for i, in := range e.inputs {
		first := slices.IndexFunc(in.items, func(p provider) bool { return plan.runtime[p.owner] != nil })
		if first < 0 {
			continue
		}
		// The provider index orders services, node outputs and features in blocks.
		end := first + 1
		for end < len(in.items) && plan.runtime[in.items[end].owner] != nil {
			end++
		}
		if !declared {
			fmt.Fprintf(body, "%s %s\n", key, typ)
			declared = true
		}
		initial := appendValues(typ+"{}."+in.name, in.items[:first])
		injected := "append(" + initial + ", result.groups." + key + "." + in.name + "...)"
		e.inputs[i].expr = appendValues(injected, in.items[end:])
		e.inputs[i].group = ""
	}
	return &e
}
