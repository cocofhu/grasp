package services

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solodiag"
	"github.com/google/uuid"
)

type diagnosticRunBinding struct {
	kind, ownerID string
	sandbox       uint
}

func (s *SandboxService) offerServerDiagnostic(raw []byte) {
	if len(raw) > 16<<10 || !(bytes.Contains(raw, []byte(`"session":`)) ||
		bytes.Contains(raw, []byte(`"solo_session":`)) || bytes.Contains(raw, []byte(`"sandbox":`)) ||
		bytes.Contains(raw, []byte(`"sandbox_id":`)) || bytes.Contains(raw, []byte(`"run_id":"solo-`))) {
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
	session := solodiag.ID(line.Session)
	if line.SoloSession != "" {
		session = solodiag.ID(line.SoloSession)
	}
	id := max(line.Sandbox, line.SandboxID)
	if id != 0 || line.RunID != "" {
		scope, ok := s.diagnosticLogScope(ctx, line.RunID, id)
		if !ok || (session != "" && session != scope.ownerID) {
			return
		}
		session, id = scope.ownerID, scope.sandbox
	}
	if session == "" {
		return
	}
	event := models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: session, SandboxID: id, At: line.At.UTC(),
		Source: "server.log", Kind: "server.log", Level: line.Level, RequestID: solodiag.ID(line.RequestID)}
	if mask, known := s.diagnosticRedactor(id); known {
		event.Detail = diagnosticDetail(mask, map[string]any{"message": line.Message, "error": line.Error})
	}
	s.recordDiagnostic(ctx, event)
}

func (s *SandboxService) diagnosticLogScope(ctx context.Context, run string, id uint) (diagnosticRunBinding, bool) {
	if run != "" {
		if !strings.HasPrefix(run, models.SoloArtifactRunPrefix) {
			return diagnosticRunBinding{}, false
		}
		if v, ok := s.diagnostics.runs.Load(run); ok {
			scope := v.(diagnosticRunBinding)
			return scope, scope.kind == models.DiagnosticOwnerSolo && (id == 0 || scope.sandbox == id)
		}
	}
	q := s.db.WithContext(ctx).Select("owner_kind", "owner_id", "sandbox_id").Where("owner_kind = ?", models.DiagnosticOwnerSolo)
	if id != 0 {
		q = q.Where("sandbox_id = ?", id)
	}
	if run != "" {
		q = q.Where("run_id = ?", run)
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

func diagnosticDetail(mask solodiag.Redactor, value map[string]any) []byte {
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
