// Package models defines the graph and settings shared by workflow definitions and run snapshots.
// The package name is part of the existing workflow import decoder's error messages.
package models

import (
	"strings"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// Graph is the workflow definition body (mirrors the frontend WFNode/WFEdge
// shape). It is stored as a JSON column on WorkflowDef / WorkflowVersion.
type Graph struct {
	Nodes     []Node     `json:"nodes"`
	Edges     []Edge     `json:"edges"`
	Variables []Variable `json:"variables,omitempty"`
	// Language overrides the language of all Agent nodes. Empty follows each Agent.
	Language string `json:"language,omitempty"`
}

// Node is a single FSM state.
type Node struct {
	ID         string         `json:"id"`
	Type       NodeType       `json:"type"`
	Label      string         `json:"label"`
	Position   Position       `json:"position"`
	Config     map[string]any `json:"config"`
	Checkpoint bool           `json:"checkpoint,omitempty"`
	// Caps is the agent node's Agent capabilities, snapshotted at run start.
	// Workflow definitions never carry it.
	Caps *agentcapabilities.AgentCapabilities `json:"caps,omitempty"`
	// Language is snapshotted at run start. Workflow definitions never carry it.
	Language string `json:"language,omitempty"`
}

// EffectiveLanguage resolves the snapshot, defaulting older run graphs to Chinese.
func (n Node) EffectiveLanguage() lang.Tag { return lang.OrDefault(lang.Tag(n.Language)) }

// LanguageOf is the language of text about node n: an Agent node's own, and
// the run's agreed language for nodes that run no Agent.
func (g Graph) LanguageOf(n *Node) lang.Tag {
	if n.Type == NodeTypeAgent {
		return n.EffectiveLanguage()
	}
	return g.AgreedLanguage()
}

// NodeLanguage is LanguageOf node id, or the default when the graph has no
// such node.
func (g Graph) NodeLanguage(id string) lang.Tag {
	if n := g.FindNode(id); n != nil {
		return g.LanguageOf(n)
	}
	return lang.Default
}

// AgreedLanguage is the language of a run graph's Agent nodes when they all
// share one, and the default otherwise. Text that belongs to the run as a
// whole renders in it.
func (g Graph) AgreedLanguage() lang.Tag {
	var agreed lang.Tag
	for _, n := range g.Nodes {
		if n.Type != NodeTypeAgent {
			continue
		}
		if l := n.EffectiveLanguage(); agreed == "" {
			agreed = l
		} else if l != agreed {
			return lang.Default
		}
	}
	return lang.OrDefault(agreed)
}

// Position is the canvas coordinate (carried for round-tripping the UI).
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// EdgeKind enumerates FSM transition semantics.
type EdgeKind string

const (
	EdgeSuccess  EdgeKind = "success"
	EdgeRollback EdgeKind = "rollback"
)

// Edge is an FSM transition between two states.
//
// SourceHandle selects an Agent's named verdict outlet. An empty handle is
// the default for its transition kind. When is decoded for legacy validation.
type Edge struct {
	ID           string   `json:"id"`
	Source       string   `json:"source"`
	SourceHandle string   `json:"sourceHandle,omitempty"`
	Target       string   `json:"target"`
	When         string   `json:"when,omitempty"`
	Label        string   `json:"label,omitempty"`
	Kind         EdgeKind `json:"kind,omitempty"`
	Carry        []string `json:"carry,omitempty"`
	MaxAttempts  int      `json:"maxAttempts,omitempty"`
}

const (
	passOutlet = "pass"
	failOutlet = "fail"
)

// The executor follows the plain success outlet on input, and either a
// named verdict outlet or the corresponding plain fallback on an Agent.
func (e Edge) matchesSource(source *Node) bool {
	if source != nil && source.Type == NodeTypeInput {
		return e.SourceHandle == "" && e.KindOrDefault() == EdgeSuccess
	}
	switch e.SourceHandle {
	case "":
		return true
	case passOutlet:
		return e.KindOrDefault() == EdgeSuccess
	case failOutlet:
		return e.KindOrDefault() == EdgeRollback
	default:
		return false
	}
}

// KindOrDefault preserves pre-session canvas graphs, which represented
// rollback by the named fail outlet alone. Never reinterpret explicit kinds.
func (e Edge) KindOrDefault() EdgeKind {
	if e.Kind != "" {
		return e.Kind
	}
	if e.SourceHandle == failOutlet {
		return EdgeRollback
	}
	return EdgeSuccess
}

// Variable declares a workflow value. Launchers collect values marked Ask
// and seed the remaining values from the saved definition.
type Variable struct {
	Name     string       `json:"name"`
	Type     VariableType `json:"type"` // string | paragraph | number | bool | select
	Value    any          `json:"value,omitempty"`
	Desc     string       `json:"desc,omitempty"`     // label shown when collected at start
	Ask      bool         `json:"ask,omitempty"`      // collect from the launcher at run start
	Required bool         `json:"required,omitempty"` // ask: must be provided
	Editable bool         `json:"editable,omitempty"` // ask: launcher may override the default
	Options  string       `json:"options,omitempty"`  // select: comma-separated choices
}

// FindNode returns the node with the given id, or nil.
func (g Graph) FindNode(id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

// OutEdges returns edges leaving the given node, preserving definition order.
func (g Graph) OutEdges(nodeID string) []Edge {
	var out []Edge
	for _, e := range g.Edges {
		if e.Source == nodeID {
			out = append(out, e)
		}
	}
	return out
}

// StartNode returns the entry state: the input node if present, else the
// node with no incoming edges, else the first node.
func (g Graph) StartNode() *Node {
	if n := g.firstOfType(NodeTypeInput); n != nil {
		return n
	}
	incoming := map[string]bool{}
	for _, e := range g.Edges {
		incoming[e.Target] = true
	}
	for i := range g.Nodes {
		if !incoming[g.Nodes[i].ID] {
			return &g.Nodes[i]
		}
	}
	if len(g.Nodes) > 0 {
		return &g.Nodes[0]
	}
	return nil
}

// ValidateElements also applies to incomplete drafts. Keep the decoder
// permissive so existing definitions and immutable run snapshots remain readable.
func (g Graph) ValidateElements() error {
	ids := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		switch n.Type {
		case NodeTypeInput, NodeTypeAgent, NodeTypeOutput:
		default:
			return prompts.NewError(prompts.GraphUnknownNodeType, prompts.Args{"Type": n.Type})
		}
		id := strings.TrimSpace(n.ID)
		if id == "" {
			return prompts.NewError(prompts.GraphNodeIDBlank, nil)
		}
		if ids[id] {
			return prompts.NewError(prompts.GraphNodeIDDuplicate, prompts.Args{"ID": id})
		}
		ids[id] = true
	}
	for _, e := range g.Edges {
		kind := e.KindOrDefault()
		if e.When != "" || (kind != EdgeSuccess && kind != EdgeRollback) {
			return prompts.NewError(prompts.GraphEdgeUnsupported, prompts.Args{"Edge": e.ID})
		}
		if kind == EdgeRollback && e.MaxAttempts < 0 {
			return prompts.NewError(prompts.GraphRollbackLimitInvalid, prompts.Args{"Edge": e.ID})
		}
		if !e.matchesSource(g.FindNode(e.Source)) {
			return prompts.NewError(prompts.GraphEdgeMismatch, prompts.Args{"Edge": e.ID})
		}
	}
	return g.validateSuccessCycles()
}

// Consider all routes for reachability, including nodes entered only by
// rollback. Only success edges participate in cycle detection. Removing
// sources iteratively avoids recursion on large imported graphs.
func (g Graph) validateSuccessCycles() error {
	out := make(map[string][]Edge)
	for _, edge := range g.Edges {
		out[edge.Source] = append(out[edge.Source], edge)
	}
	reachable := make(map[string]bool)
	var ids []string
	for _, n := range g.Nodes {
		if n.Type == NodeTypeInput {
			reachable[n.ID] = true
			ids = append(ids, n.ID)
		}
	}
	degree := make(map[string]int)
	for i := 0; i < len(ids); i++ {
		for _, edge := range out[ids[i]] {
			if !reachable[edge.Target] {
				reachable[edge.Target] = true
				ids = append(ids, edge.Target)
			}
			if edge.KindOrDefault() == EdgeSuccess {
				degree[edge.Target]++
			}
		}
	}
	var ready []string
	for _, id := range ids {
		if degree[id] == 0 {
			ready = append(ready, id)
		}
	}
	for i := 0; i < len(ready); i++ {
		for _, edge := range out[ready[i]] {
			if edge.KindOrDefault() == EdgeSuccess {
				degree[edge.Target]--
				if degree[edge.Target] == 0 {
					ready = append(ready, edge.Target)
				}
			}
		}
	}
	if len(ready) != len(ids) {
		return prompts.NewError(prompts.GraphSuccessCycle, nil)
	}
	return nil
}

// Validate enforces the structural contract for a runnable workflow: it must
// have exactly one input node (the start) and at least one output node (the
// end), with the input having no incoming edges and outputs no outgoing edges,
// so the workflow always begins at the input and terminates at an output.
func (g Graph) Validate() error {
	if err := g.ValidateElements(); err != nil {
		return err
	}
	if len(g.Nodes) == 0 {
		return prompts.NewError(prompts.GraphEmpty, nil)
	}
	var inputs, outputs []Node
	for _, n := range g.Nodes {
		if n.Type == NodeTypeInput {
			inputs = append(inputs, n)
		} else if n.Type == NodeTypeOutput {
			outputs = append(outputs, n)
		}
	}
	if len(inputs) == 0 {
		return prompts.NewError(prompts.GraphInputMissing, nil)
	}
	if len(inputs) > 1 {
		return prompts.NewError(prompts.GraphInputMultiple, nil)
	}
	if len(outputs) == 0 {
		return prompts.NewError(prompts.GraphOutputMissing, nil)
	}
	incoming := map[string]bool{}
	outgoing := map[string]bool{}
	for _, e := range g.Edges {
		incoming[e.Target] = true
		outgoing[e.Source] = true
	}
	if incoming[inputs[0].ID] {
		return prompts.NewError(prompts.GraphInputHasIncoming, nil)
	}
	for _, o := range outputs {
		if outgoing[o.ID] {
			return prompts.NewError(prompts.GraphOutputHasOutgoing, nil)
		}
	}
	for _, e := range g.Edges {
		if g.FindNode(e.Source) == nil || g.FindNode(e.Target) == nil {
			return prompts.NewError(prompts.GraphEdgeDangling, prompts.Args{"Edge": e.ID})
		}
	}
	for _, n := range g.Nodes {
		if err := validateNodeLimits(n); err != nil {
			return err
		}
	}
	if err := g.ValidateTransitions(); err != nil {
		return err
	}
	return g.validateRoutes(inputs[0].ID)
}

// validateRoutes checks only reachable nodes. Detached work in progress
// does not prevent a runnable path from ending at an output.
func (g Graph) validateRoutes(input string) error {
	seen := map[string]bool{input: true}
	queue := []string{input}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		node := g.FindNode(id)
		if node.Type == NodeTypeOutput {
			continue
		}
		success := false
		for _, edge := range g.OutEdges(id) {
			if !seen[edge.Target] {
				seen[edge.Target] = true
				queue = append(queue, edge.Target)
			}
			success = success || edge.KindOrDefault() == EdgeSuccess
		}
		if !success {
			return prompts.NewError(prompts.GraphSuccessMissing, prompts.Args{"Node": id})
		}
	}
	return nil
}

// MaxNudgeRetries bounds a node's config.nudgeRetries.
const MaxNudgeRetries = 10

// validateNodeLimits checks the run-limit knobs a node may carry: timeout
// (Agent minutes per visit, 0 or absent uses the platform cap) and nudgeRetries (re-prompts
// per kind, 0..MaxNudgeRetries; absent = default).
func validateNodeLimits(n Node) error {
	name := n.Label
	if name == "" {
		name = n.ID
	}
	if v, ok := n.Config["timeout"]; ok && v != nil {
		f, isNum := v.(float64)
		if iv, isInt := v.(int); isInt {
			f, isNum = float64(iv), true
		}
		if !isNum || f < 0 {
			return prompts.NewError(prompts.GraphTimeoutInvalid, prompts.Args{"Node": name})
		}
	}
	if v, ok := n.Config["nudgeRetries"]; ok && v != nil {
		f, isNum := v.(float64)
		if iv, isInt := v.(int); isInt {
			f, isNum = float64(iv), true
		}
		if !isNum || f != float64(int(f)) || f < 0 || f > MaxNudgeRetries {
			return prompts.NewError(prompts.GraphNudgeInvalid, prompts.Args{"Node": name, "Max": MaxNudgeRetries})
		}
	}
	return nil
}

// ValidateTransitions is shared by launch and recovery. A failed review must
// return to the reviewer before the workflow can proceed to delivery.
func (g Graph) ValidateTransitions() error {
	next := make(map[string]string)
	rollbacks := make(map[string]Edge)
	for _, edge := range g.Edges {
		_, duplicate := next[edge.Source]
		if edge.KindOrDefault() == EdgeRollback {
			_, duplicate = rollbacks[edge.Source]
			rollbacks[edge.Source] = edge
		} else {
			next[edge.Source] = edge.Target
		}
		if duplicate {
			name := edge.Source
			if n := g.FindNode(name); n != nil && strings.TrimSpace(n.Label) != "" {
				name = n.Label
			}
			return prompts.NewError(prompts.GraphFanoutAmbiguous, prompts.Args{"Node": name})
		}
	}
	types := make(map[string]NodeType, len(g.Nodes))
	for _, node := range g.Nodes {
		types[node.ID] = node.Type
	}
	for _, edge := range rollbacks {
		// A bounded self-retry is supported by existing snapshots. Every
		// other target must lead back by success edges alone.
		id := edge.Target
		for steps := 0; id != edge.Source && id != "" && steps < len(g.Nodes); steps++ {
			if types[id] != NodeTypeAgent {
				break
			}
			id = next[id]
		}
		if types[edge.Source] != NodeTypeAgent || id != edge.Source {
			return prompts.NewError(prompts.GraphEdgeMismatch, prompts.Args{"Edge": edge.ID})
		}
	}
	return nil
}

func (g Graph) firstOfType(t NodeType) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].Type == t {
			return &g.Nodes[i]
		}
	}
	return nil
}
