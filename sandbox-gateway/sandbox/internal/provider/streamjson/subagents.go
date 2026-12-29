package streamjson

import (
	"encoding/json"
	"strings"

	"backend/internal/provider"
	"backend/internal/provider/oneshot"
)

// The stream-json family shares a parser, but only Claude Code defines this
// task protocol. Correlation is local to a single CLI invocation.
type claudeTasks struct {
	calls  map[string]*claudeTask
	byTask map[string]string
	masked map[string]bool
}

type claudeTask struct {
	taskID, runID     string
	background        bool
	terminal, summary string
}

func (task *claudeTask) matches(id, run string) bool {
	return (task.taskID == "" || id == "" || task.taskID == id) &&
		(task.runID == "" || run == "" || task.runID == run)
}

func (d *codec) newTasks() *claudeTasks {
	if d.c.AgentName != provider.ClaudeCode {
		return nil
	}
	return &claudeTasks{calls: make(map[string]*claudeTask), byTask: make(map[string]string), masked: make(map[string]bool)}
}

func observe(res *oneshot.ParseResult, e provider.SubagentEvent) {
	res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindSubagent, Subagent: &e})
}

func (t *claudeTasks) start(res *oneshot.ParseResult, b contentBlock) bool {
	if b.Name != "Agent" && b.Name != "Task" {
		return false
	}
	var args struct {
		Description  string `json:"description"`
		SubagentType string `json:"subagent_type"`
		Background   bool   `json:"run_in_background"`
	}
	if b.ID == "" || json.Unmarshal(b.Input, &args) != nil || (args.Description == "" && args.SubagentType == "") {
		// Keep an unrecognized invocation as a generic tool without publishing
		// its private prompt or the corresponding result.
		if b.ID != "" {
			t.masked[b.ID] = true
		}
		res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindToolUse, ToolCallID: b.ID, ToolTitle: b.Name})
		return true
	}
	if t.calls[b.ID] == nil {
		t.calls[b.ID] = &claudeTask{background: args.Background}
		name, task := args.SubagentType, args.Description
		if name == "" {
			name, task = task, ""
		}
		observe(res, provider.SubagentEvent{ID: b.ID, Name: name, Prompt: task, Status: "running"})
	}
	return true
}

// A tool_result may be just a launch receipt. Only AgentOutput identifies
// a finished report; the raw block can include internal paths and call data.
func (t *claudeTasks) result(res *oneshot.ParseResult, b contentBlock, ev streamEvent) bool {
	id := b.resultID()
	if t.masked[id] {
		m := oneshot.Msg{Kind: oneshot.KindToolResult, ToolCallID: id}
		if b.IsError {
			m.ToolStatus = "failed"
		}
		res.Msgs = append(res.Msgs, m)
		return true
	}
	task := t.calls[id]
	var out struct {
		TaskID  string         `json:"taskId"`
		Status  string         `json:"status"`
		AgentID string         `json:"agentId"`
		Content []contentBlock `json:"content"`
	}
	// tool_use_result belongs to the envelope, never guess among siblings.
	if len(ev.Message.Content) == 1 && len(ev.ToolUseResult) > 0 {
		_ = json.Unmarshal(ev.ToolUseResult, &out)
	}
	if task == nil {
		// A detached launch receipt can arrive after resume without its
		// original call. It contains instructions intended for the model.
		return out.AgentID != "" && (out.Status == "completed" || out.Status == "async_launched") ||
			out.TaskID != "" && out.Status == "remote_launched"
	}
	if out.Status == "remote_launched" {
		out.AgentID = out.TaskID
	}
	if !task.matches(out.AgentID, "") {
		return true
	}
	e := provider.SubagentEvent{ID: id}
	switch {
	case b.IsError:
		e.Status = "failed"
	case out.Status == "completed":
		e.Status = "completed"
		var text strings.Builder
		for _, c := range out.Content {
			if c.Type == "text" {
				text.WriteString(c.Text)
			}
		}
		e.Result = text.String()
	case out.Status == "async_launched" || out.Status == "remote_launched" || task.background:
		if task.taskID == "" && out.AgentID != "" {
			task.taskID = out.AgentID
			t.byTask[out.AgentID] = id
		}
		return true
	default:
		e.Status = "unknown"
	}
	task.record(res, e)
	return true
}

// Foreground tasks can send the same completion first in a task
// notification and then in AgentOutput. An authoritative, more detailed
// report can replace a summary, but a late receipt cannot change the outcome.
func (task *claudeTask) record(res *oneshot.ParseResult, e provider.SubagentEvent) {
	prefix := e.Result[:min(len(e.Result), 16<<10)]
	if task.terminal != "" {
		if task.terminal != "completed" || e.Status != "completed" || e.Result == "" || prefix == task.summary {
			return
		}
	}
	if e.Status != "unknown" {
		task.terminal = e.Status
		// Retain only the displayed prefix for duplicate detection.
		task.summary = strings.Clone(prefix)
	}
	observe(res, e)
}

// SDK task notifications also cover shells, monitors and MCP. Require an
// Agent tool use in this turn, then pin its task/run pair for delayed notices.
func (t *claudeTasks) systemFrame(line []byte) (res oneshot.ParseResult) {
	var e struct {
		Subtype    string `json:"subtype"`
		ToolUseID  string `json:"tool_use_id"`
		TaskID     string `json:"task_id"`
		RunID      string `json:"run_id"`
		TaskType   string `json:"task_type"`
		Status     string `json:"status"`
		Summary    string `json:"summary"`
		Ambient    bool   `json:"ambient"`
		Background bool   `json:"is_backgrounded"`
	}
	if json.Unmarshal(line, &e) != nil || e.Ambient || e.TaskType != "" && e.TaskType != "local_agent" && e.TaskType != "remote_agent" {
		return
	}
	id := e.ToolUseID
	if id == "" {
		id = t.byTask[e.TaskID]
	}
	task := t.calls[id]
	if task == nil || task.terminal != "" || !task.matches(e.TaskID, e.RunID) {
		return
	}
	switch e.Subtype {
	case "task_started":
		if e.TaskID != "" {
			task.taskID, task.runID = e.TaskID, e.RunID
			task.background = task.background || e.Background
			t.byTask[e.TaskID] = id
		}
	case "task_notification":
		status := e.Status
		switch status {
		case "completed", "failed":
		case "stopped":
			status = "cancelled"
		default:
			return
		}
		task.record(&res, provider.SubagentEvent{ID: id, Status: status, Result: e.Summary})
	}
	return
}

// Forwarded messages can carry private reasoning or intermediate text. Only
// expose tool names and status; the report comes from the parent AgentOutput.
func (t *claudeTasks) childFrame(id string, ev streamEvent) (res oneshot.ParseResult) {
	if t == nil || ev.Message == nil {
		return
	}
	task := t.calls[id]
	if task == nil || task.terminal != "" || !task.matches(ev.AgentID, "") {
		return
	}
	for _, b := range ev.Message.Content {
		switch {
		case ev.Type == "assistant" && b.Type == "tool_use" && b.ID != "":
			observe(&res, provider.SubagentEvent{ID: id, ToolID: b.ID, ToolTitle: b.Name, ToolStatus: "running"})
		case ev.Type == "user" && b.Type == "tool_result" && b.resultID() != "":
			status := "completed"
			if b.IsError {
				status = "failed"
			}
			observe(&res, provider.SubagentEvent{ID: id, ToolID: b.resultID(), ToolStatus: status})
		}
	}
	return
}
