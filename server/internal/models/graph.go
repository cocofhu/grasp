package models

import (
	"strings"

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
	Caps *AgentCapabilities `json:"caps,omitempty"`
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
	EdgeFailure  EdgeKind = "failure"
	EdgeRollback EdgeKind = "rollback"
)

// Edge is an FSM transition between two states.
//
// SourceHandle names the source node outlet the edge leaves from. Nodes with
// named outlets (branch cases, gate agents' pass/fail, human gate actions)
// report the taken outlet as outputs.action; the engine follows the edge whose
// SourceHandle equals it. Edges without a handle leave the default outlet.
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

// KindOrDefault returns the transition kind; an omitted kind means success.
func (e Edge) KindOrDefault() EdgeKind {
	if e.Kind == "" {
		return EdgeSuccess
	}
	return e.Kind
}

// Variable is a workflow-level global variable definition. All run state is a
// global variable: those with Ask=true are collected at run start (the former
// "input fields"), the rest are engine-seeded working state mutated by set_var.
type Variable struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // string | paragraph | number | bool | select
	Value    any    `json:"value,omitempty"`
	Desc     string `json:"desc,omitempty"`     // label shown when collected at start
	Ask      bool   `json:"ask,omitempty"`      // collect from the launcher at run start
	Required bool   `json:"required,omitempty"` // ask: must be provided
	Editable bool   `json:"editable,omitempty"` // ask: launcher may override the default
	Options  string `json:"options,omitempty"`  // select: comma-separated choices
}

// AcpEvent is one streamed agent event (mirrors the frontend AcpEvent).
type AcpEvent struct {
	T        int           `json:"t"`
	Kind     string        `json:"kind"` // message|thought|plan|tool_call|commands|segment|prompt|turn_end|timeline|liveness
	Title    string        `json:"title,omitempty"`
	Text     string        `json:"text,omitempty"`
	Status   string        `json:"status,omitempty"`
	Artifact *ArtifactMeta `json:"artifact,omitempty"`
	// At is the RFC3339 wall time; set on prompt (turn start) and turn_end.
	At string `json:"at,omitempty"`
	// Usage is the turn's token accounting; set on turn_end only.
	Usage *TokenUsage `json:"usage,omitempty"`
	// Truncated marks a prompt whose Text was cut (storage cap or DTO preview).
	Truncated bool `json:"truncated,omitempty"`
	// Parts is set on kind=timeline only: the open agent row as it happened
	// (thought, tool and message steps interleaved).
	Parts []AcpPart `json:"parts,omitempty"`
	// Liveness is set on kind=liveness only (live stream, never persisted).
	Liveness *AcpLiveness `json:"liveness,omitempty"`
}

// AcpKindLiveness carries the sandbox's latest view of whether the Agent is
// active, so a quiet but busy turn is visibly alive.
const AcpKindLiveness = "liveness"

// AcpLiveness is one sandbox heartbeat: activity since the previous one and
// how long the Agent has gone without any.
type AcpLiveness struct {
	Active   bool   `json:"active"`
	CPUMs    int64  `json:"cpuMs"`
	IOBytes  int64  `json:"ioBytes"`
	IdleSec  int    `json:"idleSec"`
	LimitSec int    `json:"limitSec"`
	LastTool string `json:"lastTool,omitempty"`
}

// AcpKindTimeline carries the ordered steps of the open agent row. It follows
// the flat thought/tool_call/message events, which stay for older consumers.
const AcpKindTimeline = "timeline"

// AcpPartSteer is a reply step holding user input the running turn took
// mid-flight (a steer); Text is what the user sent.
const AcpPartSteer = "steer"

// AcpPart is one step of an agent reply.
type AcpPart struct {
	Kind string `json:"kind"` // thought|message|tool|steer
	Text string `json:"text,omitempty"`
	// ImageURLs carries image attachments on steer steps. Other parts leave it empty.
	ImageURLs []string `json:"imageURLs,omitempty"`
	// Tool steps only. Summary is the redacted one-line argument (command,
	// path, URL…); Input / Output are redacted, truncated details.
	Title   string `json:"title,omitempty"`
	Status  string `json:"status,omitempty"`
	Summary string `json:"summary,omitempty"`
	Input   string `json:"input,omitempty"`
	Output  string `json:"output,omitempty"`
	// DurationMs is how long a finished tool ran (0 = unknown).
	DurationMs int64 `json:"durationMs,omitempty"`
}

// eventsForReply leaves full-session snapshot history out of a message's
// projection. Runtime snapshots keep older turns outside prompt markers;
// retain this reply's brackets, including any hidden follow-up prompts. A
// combined wrap-up/reply can have old snapshot events between those brackets.
// Legacy snapshots without prompt markers end each turn with a timeline.
// Projection must not change the full Events saved for the node transcript.
func eventsForReply(events []AcpEvent) []AcpEvent {
	for i, event := range events {
		if event.Kind == AcpKindPrompt {
			var reply []AcpEvent
			open := false
			for _, current := range events[i:] {
				if current.Kind == AcpKindPrompt {
					open = true
				}
				if open {
					reply = append(reply, current)
				}
				if current.Kind == AcpKindTurnEnd {
					open = false
				}
			}
			return reply
		}
	}
	seenTimeline := false
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == AcpKindTimeline {
			if seenTimeline {
				return events[i+1:]
			}
			seenTimeline = true
		}
	}
	return events
}

// SteerText is how a steer reads in the record: its text, then what it
// attached in language l, so input that is only attachments still shows.
func SteerText(l lang.Tag, text string, fileNames []string, images int) string {
	var attached []string
	for _, name := range fileNames {
		if name = strings.TrimSpace(name); name != "" {
			attached = append(attached, name)
		}
	}
	if images > 0 {
		attached = append(attached, prompts.Text(l, prompts.AnnotationImages, prompts.Args{"Count": images}))
	}
	text = strings.TrimSpace(text)
	if len(attached) == 0 {
		return text
	}
	line := prompts.Text(l, prompts.AnnotationAttachments, prompts.Args{"List": strings.Join(attached, prompts.Text(l, prompts.CommonListSeparator, nil))})
	if text == "" {
		return line
	}
	return text + "\n" + line
}

// SteerTexts lists the input a reply's turn took mid-flight, in order.
func SteerTexts(parts []AcpPart) []string {
	var out []string
	for _, p := range parts {
		if p.Kind == AcpPartSteer && strings.TrimSpace(p.Text) != "" {
			out = append(out, strings.TrimSpace(p.Text))
		}
	}
	return out
}

// PartsForReply returns the steps of this reply's last timeline event (the row the
// tools and narration of a persisted agent turn belong to), or nil. When the
// stored reply text differs from the streamed narration (the engine cleaned
// it), message steps are replaced by one final step carrying text, so the
// timeline never shows what the reply itself dropped.
func PartsForReply(events []AcpEvent, text string) []AcpPart {
	events = eventsForReply(events)
	var parts []AcpPart
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == AcpKindTimeline {
			parts = events[i].Parts
			break
		}
	}
	if len(parts) == 0 {
		return nil
	}
	var said strings.Builder
	for _, p := range parts {
		if p.Kind == "message" {
			said.WriteString(p.Text)
		}
	}
	if strings.TrimSpace(said.String()) == strings.TrimSpace(text) {
		return parts
	}
	out := make([]AcpPart, 0, len(parts)+1)
	for _, p := range parts {
		if p.Kind != "message" {
			out = append(out, p)
		}
	}
	if strings.TrimSpace(text) != "" {
		out = append(out, AcpPart{Kind: "message", Text: text})
	}
	return out
}

// Transcript-only event kinds appended around each persisted chat turn.
const (
	AcpKindPrompt  = "prompt"
	AcpKindTurnEnd = "turn_end"
)

// ArtifactMeta marks an event as a grasp-tool write.
type ArtifactMeta struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// TraceEntry is one FSM state-trace event (enter/exit/transition/rollback).
// Iteration is the per-node execution index at the time of the event (set on
// enter), letting the UI label repeated visits ("第 N 次执行").
type TraceEntry struct {
	At        string   `json:"at"`
	NodeID    string   `json:"nodeId"`
	Event     string   `json:"event"`
	Iteration int      `json:"iteration,omitempty"`
	Detail    string   `json:"detail,omitempty"`
	Kind      EdgeKind `json:"kind,omitempty"`
	To        string   `json:"to,omitempty"`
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

// Validate enforces the structural contract for a runnable workflow: it must
// have exactly one input node (the start) and at least one output node (the
// end), with the input having no incoming edges and outputs no outgoing edges,
// so the workflow always begins at the input and terminates at an output.
func (g Graph) Validate() error {
	if len(g.Nodes) == 0 {
		return prompts.NewError(prompts.GraphEmpty, nil)
	}
	var inputs, outputs []Node
	for _, n := range g.Nodes {
		switch n.Type {
		case NodeTypeInput:
			inputs = append(inputs, n)
		case NodeTypeOutput:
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
	return g.validateSuccessFanout()
}

// MaxNudgeRetries bounds a node's config.nudgeRetries.
const MaxNudgeRetries = 10

// validateNodeLimits checks the run-limit knobs a node may carry: timeout
// (node total minutes; 0 or absent = unlimited) and nudgeRetries (re-prompts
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

// validateSuccessFanout rejects an ambiguous success fan-out: more than one
// unconditional (no `when` guard) success edge leaving the same outlet. The
// FSM takes exactly one outgoing edge per node — it never forks — so two
// guardless edges on one outlet mean only the first ever runs.
func (g Graph) validateSuccessFanout() error {
	type outlet struct{ source, handle string }
	counts := map[outlet]int{}
	for _, e := range g.Edges {
		if e.KindOrDefault() != EdgeSuccess || strings.TrimSpace(e.When) != "" {
			continue
		}
		key := outlet{e.Source, e.SourceHandle}
		counts[key]++
		if counts[key] > 1 {
			name := e.Source
			if n := g.FindNode(e.Source); n != nil && strings.TrimSpace(n.Label) != "" {
				name = n.Label
			}
			return prompts.NewError(prompts.GraphFanoutAmbiguous, prompts.Args{"Node": name})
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
