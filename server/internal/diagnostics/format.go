package diagnostics

import (
	"encoding/json"
	"time"
)

const Format = "grasp.diagnostics/1"

type TimelineEntry struct {
	TargetNodeID  string    `json:"targetNodeId,omitempty"`
	RunID         string    `json:"runId,omitempty"`
	NodeID        string    `json:"nodeId,omitempty"`
	Iteration     int       `json:"iteration,omitempty"`
	SessionID     string    `json:"sessionId,omitempty"`
	At            time.Time `json:"ts"`
	TimeKind      string    `json:"tsKind,omitempty"`
	Source        string    `json:"source"`
	Seq           uint64    `json:"seq"`
	Kind          string    `json:"kind"`
	Level         string    `json:"level,omitempty"`
	SandboxID     uint      `json:"sandboxId,omitempty"`
	TurnID        string    `json:"turnId,omitempty"`
	OpID          string    `json:"opId,omitempty"`
	SID           string    `json:"sid,omitempty"`
	ToolID        string    `json:"toolCallId,omitempty"`
	Tool          string    `json:"tool,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	Instance      string    `json:"providerInstance,omitempty"`
	PriorInstance string    `json:"previousProviderInstance,omitempty"`
	Status        string    `json:"status,omitempty"`
	Previous      string    `json:"previous,omitempty"`
	Count         int64     `json:"count,omitempty"`
}

type Source struct {
	ID      string     `json:"id"`
	Status  string     `json:"status"`
	Reason  string     `json:"reason,omitempty"`
	Records int        `json:"records"`
	Bytes   int        `json:"bytes"`
	From    *time.Time `json:"from,omitempty"`
	To      *time.Time `json:"to,omitempty"`
}

func (s *Source) Observe(records, size int, from, to time.Time) {
	if s.Status == "empty" {
		s.Status = "ok"
	}
	if records > 0 {
		switch s.Status {
		case "failed", "timeout", "not_supported", "missing":
			s.Status = "partial"
		}
	}
	s.Records += records
	s.Bytes += size
	if !from.IsZero() && (s.From == nil || from.Before(*s.From)) {
		s.From = &from
	}
	if !to.IsZero() && (s.To == nil || to.After(*s.To)) {
		s.To = &to
	}
}

// MarshalManifest adds the common archive header to owner-specific coverage.
func MarshalManifest(cutoff time.Time, include, complete bool, commit string, sources []Source, meta map[string]any) ([]byte, error) {
	meta["format"] = Format
	meta["cutoff"] = cutoff
	meta["exportedAt"] = time.Now().UTC()
	meta["includeContent"] = include
	meta["serverCommit"] = commit
	meta["sources"] = sources
	meta["complete"] = complete
	meta["redaction"] = map[string]string{"rules": Format, "knownValues": "scoped_at_capture"}
	return json.MarshalIndent(meta, "", "  ")
}
