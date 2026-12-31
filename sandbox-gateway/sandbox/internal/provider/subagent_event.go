package provider

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SubagentEvent describes a public observation within the current parent turn.
// ID and RunID are opaque correlation keys, never destinations for session RPCs.
// Result is a snapshot. Adapters must omit private instructions, thoughts, raw
// provider payloads and tool arguments. A tool can update independently of its
// owning task.
type SubagentEvent struct {
	ID, RunID, Name, Status                   string
	Prompt, Result                            string
	ToolID, ToolTitle, ToolStatus, ToolOutput string
	Backend                                   Name
	ModelID, ReasoningEffort                  string
	StartedAt, EndedAt                        time.Time
	DurationMs                                *int64
	Usage                                     *TokenUsage
}

func subagentID(id string) bool {
	return id != "" && len(id) <= 256 && utf8.ValidString(id) &&
		strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func publicField(dst map[string]any, key, raw string, limit int, env []string) {
	if raw == "" {
		return
	}
	text := RedactDiagnostic(raw, env)
	if len(text) > limit {
		for limit > 0 && !utf8.RuneStart(text[limit]) {
			limit--
		}
		text = text[:limit] + "…"
	}
	dst[key] = text
}

func publicStatus(dst map[string]any, key, value string) {
	switch value {
	case "running", "completed", "failed", "cancelled", "unknown":
		dst[key] = value
	}
}

// SubagentUpdate keeps the existing parent transport, sequence numbers,
// authorization and retention. Invalid identifiers must not collapse two
// distinct runs or promote a child's output into the parent transcript.
func SubagentUpdate(e SubagentEvent, env ...string) map[string]any {
	if !subagentID(e.ID) || e.RunID != "" && !subagentID(e.RunID) {
		return nil
	}
	child := map[string]any{"version": 1, "id": e.ID, "updatedAt": time.Now().UTC().Format(time.RFC3339Nano)}
	if e.RunID != "" {
		child["runId"] = e.RunID
	}
	publicField(child, "name", e.Name, 256, env)
	publicField(child, "prompt", e.Prompt, 2048, env)
	publicField(child, "result", e.Result, 16384, env)
	if e.Backend != "" {
		child["backend"] = string(e.Backend)
	}
	publicField(child, "modelId", e.ModelID, 256, env)
	publicField(child, "reasoningEffort", e.ReasoningEffort, 64, env)
	if !e.StartedAt.IsZero() {
		child["startedAt"] = e.StartedAt.UTC().Format(time.RFC3339Nano)
	}
	if !e.EndedAt.IsZero() && !e.EndedAt.Before(e.StartedAt) {
		child["endedAt"] = e.EndedAt.UTC().Format(time.RFC3339Nano)
	}
	if e.DurationMs != nil && *e.DurationMs >= 0 {
		child["durationMs"] = *e.DurationMs
	}
	// Keep a measured zero distinct from a missing report. These counters
	// describe only the child and never enter prompt_done accounting.
	if u := e.Usage; u != nil && u.InputTokens >= 0 && u.OutputTokens >= 0 && u.CacheReadTokens >= 0 && u.CacheWriteTokens >= 0 {
		child["usage"] = map[string]int64{
			"inputTokens": u.InputTokens, "outputTokens": u.OutputTokens,
			"cacheReadTokens": u.CacheReadTokens, "cacheWriteTokens": u.CacheWriteTokens,
		}
	}
	publicStatus(child, "status", e.Status)
	if subagentID(e.ToolID) {
		child["toolId"] = e.ToolID
		publicField(child, "toolTitle", e.ToolTitle, 256, env)
		publicField(child, "toolOutput", e.ToolOutput, 2048, env)
		publicStatus(child, "toolStatus", e.ToolStatus)
	}
	return map[string]any{"sessionUpdate": "subagent_update", "subagent": child}
}
