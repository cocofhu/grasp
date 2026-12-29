package cursorsdk

import (
	"encoding/json"
	"strings"

	"backend/internal/provider"
)

// Cursor SDK 1.4.2 exposes a single nested level on tool-call-delta.
// Do not feed it back through the parent text/usage/tool accumulator.
type taskUpdate struct {
	Type     string    `json:"type"`
	Text     string    `json:"text"`
	CallID   string    `json:"callId"`
	ToolCall *toolCall `json:"toolCall"`
}

const maxTaskReport = 16 << 10

type cursorTask struct {
	report    strings.Builder
	truncated bool
}

func (t *activeTurn) startTask(id string, call *toolCall, env []string) map[string]any {
	if t.tasks == nil {
		t.tasks = make(map[string]*cursorTask)
	}
	if t.tasks[id] != nil {
		return nil
	}
	t.tasks[id] = &cursorTask{}
	var args struct {
		Description  string `json:"description"`
		SubagentType struct {
			Name string `json:"name"`
		} `json:"subagentType"`
	}
	_ = json.Unmarshal(call.Args, &args)
	name, task := args.SubagentType.Name, args.Description
	if name == "" {
		name, task = task, ""
	}
	return provider.SubagentUpdate(provider.SubagentEvent{ID: id, Name: name, Prompt: task, Status: "running"}, env...)
}

// The SDK does not type conversationSteps. Only the public text after the
// last nested tool is a candidate report. Assemble it before redaction to
// avoid sending partial secrets or creating an event per token.
func (task *cursorTask) onDelta(id string, child *taskUpdate, env []string) map[string]any {
	switch child.Type {
	case "text-delta":
		n := maxTaskReport - task.report.Len()
		if len(child.Text) > n {
			task.truncated = true
		}
		if n > 0 {
			task.report.WriteString(clipTextAt(child.Text, n))
		}
	case "tool-call-started", "tool-call-completed":
		if child.ToolCall == nil || child.CallID == "" {
			return nil
		}
		status := "running"
		if child.Type == "tool-call-started" {
			task.report.Reset()
			task.truncated = false
		} else {
			status = taskToolStatus(child.ToolCall)
		}
		title := toolDisplayName(child.ToolCall.Type)
		return provider.SubagentUpdate(provider.SubagentEvent{ID: id, ToolID: child.CallID, ToolTitle: title, ToolStatus: status}, env...)
	}
	return nil
}

func taskToolStatus(call *toolCall) string {
	if call.Result == nil {
		return "unknown"
	}
	switch call.Result.Status {
	case "success":
		if call.Type == "mcp" {
			var result struct {
				IsError bool `json:"isError"`
			}
			if json.Unmarshal(call.Result.Value, &result) == nil && result.IsError {
				return "failed"
			}
		}
		return "completed"
	case "error":
		return "failed"
	}
	return "unknown"
}

func (t *activeTurn) finishTask(id string, call *toolCall, env []string) map[string]any {
	task := t.tasks[id]
	if task == nil {
		// The completion may belong to an earlier turn or be a duplicate.
		return nil
	}
	delete(t.tasks, id)
	e := provider.SubagentEvent{ID: id, Status: taskToolStatus(call)}
	if e.Status == "completed" {
		var v struct {
			IsBackground *bool `json:"isBackground"`
		}
		// A successful background launch only confirms acceptance.
		if json.Unmarshal(call.Result.Value, &v) != nil || v.IsBackground == nil || *v.IsBackground {
			e.Status = "unknown"
		} else {
			e.Result = task.publicReport(env)
		}
	}
	return provider.SubagentUpdate(e, env...)
}

// A value crossing the buffer boundary is not recognizable by the ordinary
// redactor. Redact complete values before dropping the unfinished token and
// enough trailing bytes to cover a partial multi-word environment value.
func (task *cursorTask) publicReport(env []string) string {
	text := task.report.String()
	if !task.truncated {
		return text
	}
	text = provider.RedactDiagnostic(text, env)
	margin := 0
	for _, entry := range env {
		_, value, _ := strings.Cut(entry, "=")
		if strings.ContainsAny(value, " \t\n\r") {
			margin = max(margin, len(value))
		}
	}
	if i := strings.LastIndexAny(text[:max(0, len(text)-margin)], " \t\n\r"); i >= 0 {
		return text[:i] + "…"
	}
	return "…"
}
