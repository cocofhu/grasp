package message

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// AcpEvent is one streamed agent event (mirrors the frontend AcpEvent).
type AcpEvent struct {
	T      int            `json:"t"`
	Kind   AcpEventKind   `json:"kind"` // message|thought|plan|tool_call|commands|segment|prompt|turn_end|timeline|liveness
	Title  string         `json:"title,omitempty"`
	Text   string         `json:"text,omitempty"`
	Status ToolCallStatus `json:"status,omitempty"`
	// At is the RFC3339 wall time; set on prompt (turn start) and turn_end.
	At string `json:"at,omitempty"`
	// Usage is the turn's token accounting; set on turn_end only.
	Usage *tokens.TokenUsage `json:"usage,omitempty"`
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
	// CreatedAt is the RFC3339 arrival time of a steer, when recorded.
	CreatedAt string `json:"createdAt,omitempty"`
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

// SteerText is how a steer reads in the record: its text, then what it
// attached in language l, so input that is only attachments still shows.
func SteerText(l i18n.Tag, text string, fileNames []string, images int) string {
	var attached []string
	for _, name := range fileNames {
		if name = strings.TrimSpace(name); name != "" {
			attached = append(attached, name)
		}
	}
	if images > 0 {
		attached = append(attached, i18n.Text(l, conversationmsg.AnnotationImages, i18n.Args{"Count": images}))
	}
	text = strings.TrimSpace(text)
	if len(attached) == 0 {
		return text
	}
	line := i18n.Text(l, conversationmsg.AnnotationAttachments, i18n.Args{"List": strings.Join(attached, i18n.Text(l, conversationmsg.CommonListSeparator, nil))})
	if text == "" {
		return line
	}
	return text + "\n" + line
}
