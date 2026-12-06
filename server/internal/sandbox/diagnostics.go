package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/models"
)

type diagnosticProbeKey struct{}
type diagnosticRequestKey struct{}

func WithDiagnosticProbe(ctx context.Context, probe func(kind, opID string)) context.Context {
	return context.WithValue(ctx, diagnosticProbeKey{}, probe)
}

func ReportDiagnosticStage(ctx context.Context, kind, opID string) {
	if probe, ok := ctx.Value(diagnosticProbeKey{}).(func(string, string)); ok {
		probe(kind, opID)
	}
}

func WithDiagnosticRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, diagnosticRequestKey{}, id)
}

func DiagnosticRequestID(ctx context.Context) string {
	value, _ := ctx.Value(diagnosticRequestKey{}).(string)
	return value
}

// DescribeDiagnosticFrame projects only protocol identifiers and finite states.
func DescribeDiagnosticFrame(raw json.RawMessage) models.DiagnosticFrame {
	f := decodeFrame(raw)
	out := models.DiagnosticFrame{Kind: "other", OpID: diagnostics.ID(f.OpID)}
	if f.Op == "queue_state" {
		out.Kind = "queue.state"
		return out
	}
	if f.Op == "error" {
		out.Kind = "agent.error"
		return out
	}
	ev := f.ev
	if out.OpID == "" {
		out.OpID = diagnostics.ID(ev.OpID)
	}
	if !ev.ReportedAt.IsZero() {
		out.At, out.TimeKind = ev.ReportedAt.UTC(), "source"
	}
	switch ev.Type {
	case "error_text":
		out.Kind = "agent.error"
	case "prompt_begin":
		out.Kind = "agent.prompt_begin"
	case "prompt_done":
		out.Kind = "agent.prompt_done"
		switch ev.StopReason {
		case "failed", "refusal", "cancelled", "end_turn", "max_tokens":
			out.Status = ev.StopReason
		}
	case "turn_segment":
		out.Kind = "agent.continued"
	case "session_update":
		kind, data := normalizeSessionUpdate(ev.Update)
		switch kind {
		case "agent_message_chunk":
			out.Kind = "model.output"
		case "agent_thought_chunk":
			out.Kind = "model.thinking"
		case "plan":
			out.Kind = "agent.plan"
		case "tool_call", "tool_call_update":
			if id, ok := data["toolCallId"].(string); ok {
				out.ToolID = diagnostics.ID(id)
			}
			status, _ := data["status"].(string)
			out.Kind = "tool.update"
			switch status {
			case "completed", "failed":
				out.Kind, out.Status = "tool.end", status
			case "pending", "in_progress":
				out.Status = status
				if kind == "tool_call" {
					out.Kind = "tool.start"
				}
			}
		}
	}
	return out
}

var ErrDiagnosticEventsUnsupported = errors.New("gateway diagnostic events unavailable")

type GatewayDiagnosticEvent struct {
	ID        uint64    `json:"id"`
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	RequestID string    `json:"requestId"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Instance  string    `json:"providerInstance"`
}

type GatewayDiagnosticPage struct {
	Events        []GatewayDiagnosticEvent `json:"events"`
	Next          uint64                   `json:"next"`
	PrunedThrough uint64                   `json:"prunedThrough"`
	HasMore       bool                     `json:"hasMore"`
}

func (m *Manager) DiagnosticEvents(ctx context.Context, id string, after uint64) (GatewayDiagnosticPage, error) {
	var page GatewayDiagnosticPage
	if m == nil || m.gw == nil {
		return page, ErrDiagnosticEventsUnsupported
	}
	path := "/api/v1/sandboxes/" + url.PathEscape(id) + "/events?after=" + strconv.FormatUint(after, 10) + "&limit=500"
	err := m.gw.do(ctx, http.MethodGet, path, nil, &page)
	if GatewayRecordMissing(err) {
		return page, ErrDiagnosticEventsUnsupported
	}
	return page, err
}

type RuntimeDiagnosticPage struct {
	Blocks  []RuntimeDiagnosticBlock `json:"blocks"`
	Missing bool                     `json:"missing"`
}

type RuntimeDiagnosticBlock struct {
	Stream  string `json:"stream"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Gap     bool   `json:"gap"`
	Content string `json:"content"`
}

// ReadRuntimeDiagnostics reads bounded pages over the existing private SSH
// route. The command only opens the diagnostic spool and never wakes a guest.
func (s *Sandbox) ReadRuntimeDiagnostics(ctx context.Context, cursors map[string]int64) (RuntimeDiagnosticPage, error) {
	var page RuntimeDiagnosticPage
	state, err := json.Marshal(cursors)
	if err != nil {
		return page, err
	}
	cmd, err := newSafeCmd("python3", "-")
	if err != nil {
		return page, err
	}
	// A JSON string literal provides the Python source with cursor data
	// separately from the fixed file-reading logic and the SSH command.
	source := "cursors = __import__('json').loads(" + strconv.Quote(string(state)) + ")\n" + runtimeDiagnosticsScript
	// JSON can use up to six output bytes for each byte of a guest log page.
	out, err := s.creds().runInputLimited(ctx, 8*time.Second, nil, cmd, strings.NewReader(source), 13<<20)
	if err != nil {
		return page, err
	}
	if json.Unmarshal(out, &page) != nil {
		return page, errors.New("invalid runtime diagnostic page")
	}
	return page, nil
}

const runtimeDiagnosticsScript = `
import json, pathlib, re
root = pathlib.Path('/var/log/grasp/diag')
if not root.is_dir():
    print(json.dumps({'missing': True}))
else:
    blocks = []
    budget = 2 * 1024 * 1024
    for directory in sorted(root.iterdir()):
        if not budget or len(blocks) >= 32:
            break
        stream = directory.name
        if directory.is_symlink() or not re.fullmatch(r'\d{8}T\d{6}-\d{1,12}', stream):
            continue
        cursor = (cursors or {}).get(stream, 0)
        for path in sorted(directory.glob('*.jsonl')):
            if budget < 65536 or len(blocks) >= 32:
                break
            if path.is_symlink() or not re.fullmatch(r'\d{8}\.jsonl', path.name):
                continue
            try:
                with path.open('rb') as f:
                    head = f.readline(256)
                    offset = json.loads(head)['stream_offset']
                    start = max(cursor, offset)
                    f.seek(len(head) + start - offset)
                    data = f.read(min(budget, 1024 * 1024))
            except (OSError, ValueError, KeyError):
                continue
            end = data.rfind(b'\n') + 1
            if not end:
                continue
            blocks.append({'stream': stream, 'from': start, 'to': start + end,
                           'gap': start > cursor, 'content': data[:end].decode('utf-8', errors='replace')})
            cursor = start + end
            budget -= end
    print(json.dumps({'blocks': blocks}, ensure_ascii=False))
`

// DiagnosticValues includes only resolved fields belonging to this MCP server.
func (m MCPServerSpec) DiagnosticValues() []string {
	values := append([]string(nil), m.DiagnosticSecrets...)
	for _, fields := range []map[string]string{m.Headers, m.Env} {
		for key, value := range fields {
			if !diagnostics.SensitiveKey(key) {
				continue
			}
			values = append(values, value)
			scheme, token, ok := strings.Cut(value, " ")
			if ok && (strings.EqualFold(scheme, "Bearer") || strings.EqualFold(scheme, "Basic")) {
				values = append(values, strings.TrimSpace(token))
			}
		}
	}
	if u, err := url.Parse(m.URL); err == nil {
		if pass, ok := u.User.Password(); ok {
			values = append(values, pass)
		}
		for k, vs := range u.Query() {
			if diagnostics.SensitiveKey(k) {
				values = append(values, vs...)
			}
		}
	}
	return values
}
