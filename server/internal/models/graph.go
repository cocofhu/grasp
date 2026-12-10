package models

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

type (
	Graph    = workflowgraph.Graph
	Node     = workflowgraph.Node
	Position = workflowgraph.Position
	EdgeKind = workflowgraph.EdgeKind
	Edge     = workflowgraph.Edge
	Variable = workflowgraph.Variable
)

const (
	EdgeSuccess     = workflowgraph.EdgeSuccess
	EdgeFailure     = workflowgraph.EdgeFailure
	EdgeRollback    = workflowgraph.EdgeRollback
	MaxNudgeRetries = workflowgraph.MaxNudgeRetries
)

// AcpEvent is one streamed agent event (mirrors the frontend AcpEvent).
type AcpEvent struct {
	T        int            `json:"t"`
	Kind     AcpEventKind   `json:"kind"` // message|thought|plan|tool_call|commands|segment|prompt|turn_end|timeline|liveness
	Title    string         `json:"title,omitempty"`
	Text     string         `json:"text,omitempty"`
	Status   ToolCallStatus `json:"status,omitempty"`
	Artifact *ArtifactMeta  `json:"artifact,omitempty"`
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

// AcpPart is one step of an agent reply.
type AcpPart struct {
	Kind AcpPartKind `json:"kind"` // thought|message|tool|steer
	Text string      `json:"text,omitempty"`
	// ImageURLs carries image attachments on steer steps. Other parts leave it empty.
	ImageURLs []string `json:"imageURLs,omitempty"`
	// Tool steps only. Summary is the redacted one-line argument (command,
	// path, URL…); Input / Output are redacted, truncated details.
	Title   string         `json:"title,omitempty"`
	Status  ToolCallStatus `json:"status,omitempty"`
	Summary string         `json:"summary,omitempty"`
	Input   string         `json:"input,omitempty"`
	Output  string         `json:"output,omitempty"`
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
		if p.Kind == AcpPartMessage {
			said.WriteString(p.Text)
		}
	}
	if strings.TrimSpace(said.String()) == strings.TrimSpace(text) {
		return parts
	}
	out := make([]AcpPart, 0, len(parts)+1)
	for _, p := range parts {
		if p.Kind != AcpPartMessage {
			out = append(out, p)
		}
	}
	if strings.TrimSpace(text) != "" {
		out = append(out, AcpPart{Kind: AcpPartMessage, Text: text})
	}
	return out
}

// ArtifactMeta marks an event as a grasp-tool write.
type ArtifactMeta struct {
	Name string           `json:"name"`
	Kind ArtifactMetaKind `json:"kind"`
}

// TraceEntry is one FSM state-trace event (enter/exit/transition/rollback).
// Iteration is the per-node execution index at the time of the event (set on
// enter), letting the UI label repeated visits ("第 N 次执行").
type TraceEntry struct {
	At        string     `json:"at"`
	NodeID    string     `json:"nodeId"`
	Event     TraceEvent `json:"event"`
	Iteration int        `json:"iteration,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	Kind      EdgeKind   `json:"kind,omitempty"`
	To        string     `json:"to,omitempty"`
}
