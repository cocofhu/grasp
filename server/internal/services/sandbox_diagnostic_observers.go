package services

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/diagnostics"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/google/uuid"
)

type diagnosticRunBinding struct {
	kind, ownerID string
	sandbox       uint
}

func (s *SandboxService) offerServerDiagnostic(raw []byte) {
	if len(raw) > 16<<10 || !(bytes.Contains(raw, []byte(`"session":`)) ||
		bytes.Contains(raw, []byte(`"solo_session":`)) || bytes.Contains(raw, []byte(`"sandbox":`)) ||
		bytes.Contains(raw, []byte(`"sandbox_id":`)) || bytes.Contains(raw, []byte(`"run_id":`)) || bytes.Contains(raw, []byte(`"run":`))) {
		return
	}
	select {
	case s.diagnostics.serverLog <- bytes.Clone(raw):
	default:
	}
}

func (s *SandboxService) captureServerDiagnostic(ctx context.Context, raw []byte) {
	var line struct {
		At          time.Time `json:"ts"`
		Level       string    `json:"level"`
		Session     string    `json:"session"`
		SoloSession string    `json:"solo_session"`
		Sandbox     uint      `json:"sandbox"`
		SandboxID   uint      `json:"sandbox_id"`
		RunID       string    `json:"run_id"`
		Run         string    `json:"run"`
		RequestID   string    `json:"request_id"`
		Message     string    `json:"msg"`
		Error       string    `json:"error"`
	}
	if json.Unmarshal(raw, &line) != nil || line.At.IsZero() {
		return
	}
	switch line.Level {
	case "debug", "info", "warn", "error", "fatal":
	default:
		return
	}
	session := diagnostics.ID(line.Session)
	if line.SoloSession != "" {
		session = diagnostics.ID(line.SoloSession)
	}
	kind := models.DiagnosticOwnerSolo
	if line.RunID == "" {
		line.RunID = line.Run
	}
	id := max(line.Sandbox, line.SandboxID)
	if id != 0 || line.RunID != "" {
		scope, ok := s.diagnosticLogScope(ctx, line.RunID, id)
		if !ok || (session != "" && (scope.kind != models.DiagnosticOwnerSolo || session != scope.ownerID)) {
			return
		}
		kind, session, id = scope.kind, scope.ownerID, scope.sandbox
	}
	if session == "" {
		return
	}
	event := models.DiagnosticEvent{OwnerKind: kind, OwnerID: session, SandboxID: id, At: line.At.UTC(),
		Source: "server.log", Kind: "server.log", Level: line.Level, RequestID: diagnostics.ID(line.RequestID)}
	if mask, known := s.diagnosticRedactor(id); known {
		event.Detail = diagnosticDetail(mask, map[string]any{"message": line.Message, "error": line.Error})
	}
	s.recordDiagnostic(ctx, event)
}

func (s *SandboxService) diagnosticLogScope(ctx context.Context, run string, id uint) (diagnosticRunBinding, bool) {
	if run != "" {
		if !strings.HasPrefix(run, models.SoloArtifactRunPrefix) && id == 0 {
			// Multiple guests can run concurrently. A run-only record has no
			// proven sandbox or credential scope, so retain just its metadata.
			var row models.Run
			err := s.db.WithContext(ctx).Select("id").Take(&row, "id = ?", run).Error
			return diagnosticRunBinding{kind: models.DiagnosticOwnerRun, ownerID: run}, err == nil
		}
		if v, ok := s.diagnostics.runs.Load(run); ok {
			scope := v.(diagnosticRunBinding)
			return scope, scope.kind == models.DiagnosticOwnerSolo && (id == 0 || scope.sandbox == id)
		}
	}
	q := s.db.WithContext(ctx).Select("owner_kind", "owner_id", "sandbox_id")
	if id != 0 {
		q = q.Where("sandbox_id = ?", id)
	}
	if run != "" {
		kind := models.DiagnosticOwnerRun
		if strings.HasPrefix(run, models.SoloArtifactRunPrefix) {
			kind = models.DiagnosticOwnerSolo
		}
		q = q.Where("owner_kind = ? AND run_id = ?", kind, run)
	}
	var instance models.DiagnosticSandbox
	err := q.Take(&instance).Error
	return diagnosticRunBinding{kind: instance.OwnerKind, ownerID: instance.OwnerID, sandbox: instance.SandboxID}, err == nil
}

// ObserveDiagnosticMCP is called only after MCP transport authorization. The
// active run binding comes from the same server-owned sandbox attribution.
func (s *SandboxService) ObserveDiagnosticMCP(run, tool string) func(map[string]any, string, bool) {
	v, ok := s.diagnostics.runs.Load(run)
	if !ok {
		return nil
	}
	scope := v.(diagnosticRunBinding)
	ctx := context.Background()
	start := time.Now().UTC()
	op := uuid.NewString()
	base := models.DiagnosticEvent{OwnerKind: scope.kind, OwnerID: scope.ownerID, SandboxID: scope.sandbox,
		Source: "mcp.activity", Tool: tool, OpID: op, At: start, Kind: "mcp.start", Level: "info"}
	s.recordDiagnostic(ctx, base)
	return func(args map[string]any, result string, failed bool) {
		event := base
		event.Kind, event.Status, event.At = "mcp.end", "ok", time.Now().UTC()
		event.Count = event.At.Sub(start).Milliseconds()
		if failed {
			event.Status, event.Level = "failed", "error"
		}
		if mask, known := s.diagnosticRedactor(scope.sandbox); known {
			if len(result) > 8<<10 {
				result = "[result exceeded capture limit]"
			}
			event.Detail = diagnosticDetail(mask, map[string]any{"arguments": args, "result": result})
		}
		s.recordDiagnostic(ctx, event)
	}
}

func diagnosticDetail(mask diagnostics.Redactor, value map[string]any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	data = mask.JSON(data)
	if len(data) > 8<<10 {
		return []byte(`{"omitted":"capture_limit"}`)
	}
	return data
}
