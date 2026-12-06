package services

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/textutil"
)

const (
	diagnosticTailFrames = 200
	diagnosticTurnBytes  = 512 << 10
)

type soloDiagnosticLive struct {
	TurnID    string
	Phase     string
	Status    string
	SandboxID uint
	Execution *models.ChatExecution
	Events    []json.RawMessage
	Trace     models.SoloDiagnosticTurn
}

type diagnosticQueueEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Position int    `json:"position"`
}

func (s *SoloService) traceDiagnosticSession(ctx context.Context, row *models.SoloSession, kind, status string) {
	s.sbx.recordDiagnostic(ctx, models.DiagnosticEvent{OwnerKind: models.DiagnosticOwnerSolo, OwnerID: row.ID, SandboxID: row.SandboxID, Kind: kind, Status: status})
}

func (c *soloChat) recordTurnDiagnostic(ctx context.Context, kind, status string, sandboxID uint, opID string) {
	c.mu.Lock()
	turnID := c.turnID
	c.mu.Unlock()
	c.svc.sbx.recordDiagnostic(ctx, models.DiagnosticEvent{
		OwnerKind: models.DiagnosticOwnerSolo, OwnerID: c.id, TurnID: turnID, SandboxID: sandboxID, Kind: kind, Status: status, OpID: opID,
	})
}

// observeDiagnosticFrame is called with c.mu held, alongside the persisted
// replay. It keeps only metadata for frames beyond the old replay limit.
func (c *soloChat) observeDiagnosticFrame(raw json.RawMessage, now time.Time) {
	trace := &c.diagnostic
	if trace.StartedAt.IsZero() {
		trace.StartedAt = now
	}
	seq := trace.Received
	trace.Received++
	if len(c.events) < soloMaxEvents {
		trace.OffsetsMS = append(trace.OffsetsMS, now.Sub(trace.StartedAt).Milliseconds())
		return
	}
	frame := sandbox.DescribeDiagnosticFrame(raw)
	if frame.At.IsZero() {
		frame.At, frame.TimeKind = now.UTC(), "observed"
	}
	frame.Index = seq
	if len(trace.Tail) < diagnosticTailFrames {
		trace.Tail = append(trace.Tail, frame)
	} else {
		trace.Tail[(seq-soloMaxEvents)%diagnosticTailFrames] = frame
	}
}

func cloneDiagnosticTurn(turn models.SoloDiagnosticTurn) models.SoloDiagnosticTurn {
	turn.OffsetsMS = slices.Clone(turn.OffsetsMS)
	turn.Tail = slices.Clone(turn.Tail)
	slices.SortFunc(turn.Tail, func(a, b models.DiagnosticFrame) int { return a.Index - b.Index })
	return turn
}

// diagnosticCutoff takes the active or settling frame slice and cutoff under
// the same lock. The bytes inside each frame are immutable.
func (s *SoloService) diagnosticCutoff(id string, content bool) (time.Time, *soloDiagnosticLive, []diagnosticQueueEntry) {
	c := s.lookup(id)
	queue := []diagnosticQueueEntry{}
	if c == nil {
		return time.Now().UTC(), nil, queue
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, item := range c.sess.View().Pending {
		kind := "prompt"
		if item.Command.Name != "" {
			kind = "command"
		}
		queue = append(queue, diagnosticQueueEntry{ID: item.ID, Kind: kind, Position: i + 1})
	}
	cutoff := time.Now().UTC()
	if c.settling != nil {
		copy := *c.settling
		return cutoff, &copy, queue
	}
	if c.turnID == "" || c.phase == "" {
		return cutoff, nil, queue
	}
	trace := cloneDiagnosticTurn(c.diagnostic)
	if content {
		trace.Reply = c.reply.Text()
	}
	return cutoff, &soloDiagnosticLive{
		TurnID: c.turnID, Phase: c.phase, SandboxID: c.sandboxID, Execution: c.execution,
		Events: slices.Clone(c.events), Trace: trace,
	}, queue
}

func (s *SoloService) diagnosticTurnContent(trace *models.SoloDiagnosticTurn, id uint, input, reply string, frames []json.RawMessage) {
	mask, known := s.sbx.diagnosticRedactor(id)
	if !known {
		trace.Input, trace.Reply = "", ""
		return
	}
	trace.ContentReady = true
	trace.Input = textutil.TruncateBytes(mask.Text(input), 64<<10, "…")
	trace.Reply = textutil.TruncateBytes(mask.Text(reply), 64<<10, "…")
	trace.Details = make(map[int]json.RawMessage)
	budget := diagnosticTurnBytes - len(trace.Input) - len(trace.Reply)
	inspected := 0
	for i, raw := range frames {
		inspected += len(raw)
		if budget < 256 || inspected > 2<<20 {
			trace.ContentCapped = true
			break
		}
		if len(raw) > 128<<10 {
			trace.ContentCapped = true
			continue
		}
		clean := mask.JSON(raw)
		if len(clean) > budget {
			trace.ContentCapped = true
			continue
		}
		if len(clean) > 0 {
			trace.Details[i] = clean
			budget -= len(clean)
		}
	}
}
