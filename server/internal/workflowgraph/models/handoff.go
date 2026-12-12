package models

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// HandoffMaxRunes limits a single downstream instruction.
const HandoffMaxRunes = 2000

// HandoffTarget is one downstream consumer of a node's handoff. Outlet is the
// source handle (pass or fail) or the outgoing transition kind.
type HandoffTarget struct {
	NodeID string   `json:"nodeId"`
	Label  string   `json:"label,omitempty"`
	Type   NodeType `json:"type,omitempty"`
	Outlet string   `json:"outlet,omitempty"`
}

// HandoffTargets renders in the language of whoever reads the text.
type HandoffTargets []HandoffTarget

func (t HandoffTargets) Text(l lang.Tag) string { return HandoffTargetsText(l, t) }

// HandoffTargetsText renders targets for prompts / tool errors.
func HandoffTargetsText(l lang.Tag, targets []HandoffTarget) string {
	parts := make([]string, 0, len(targets))
	for _, t := range targets {
		name := strings.TrimSpace(t.Label)
		if name == "" {
			name = t.NodeID
		}
		s := prompts.Text(l, prompts.RuntimeHandoffTarget, prompts.Args{"Name": name, "ID": t.NodeID})
		if t.Outlet != "" {
			s += prompts.Text(l, prompts.RuntimeHandoffTargetOutlet, prompts.Args{"Outlet": t.Outlet})
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, prompts.Text(l, prompts.CommonListSeparator, nil))
}

// HandoffTargets lists the distinct downstream agents reached by each outlet.
// Output nodes consume no instructions. A rollback to the current agent does
// not need a separate handoff.
func (g Graph) HandoffTargets(node *Node) []HandoffTarget {
	if node == nil {
		return nil
	}
	var out []HandoffTarget
	type destination struct{ id, outlet string }
	seen := make(map[destination]bool)
	for _, edge := range g.OutEdges(node.ID) {
		kind := edge.KindOrDefault()
		if kind != EdgeSuccess && kind != EdgeRollback {
			continue
		}
		next := g.FindNode(edge.Target)
		if next == nil || next.Type != NodeTypeAgent || next.ID == node.ID {
			continue
		}
		outlet := edge.SourceHandle
		if outlet == "" {
			outlet = string(kind)
		}
		key := destination{next.ID, outlet}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, HandoffTarget{NodeID: next.ID, Label: next.Label, Type: next.Type, Outlet: outlet})
	}
	return out
}
