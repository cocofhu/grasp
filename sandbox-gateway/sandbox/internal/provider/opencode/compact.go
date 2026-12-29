package opencode

import (
	"context"
	"errors"
	"net/http"
	"time"

	"backend/internal/provider"
)

type compactRun struct {
	old      map[string]bool
	message  string
	usage    *tokens
	idle     chan struct{}
	observed bool
	state    provider.CompactState
}

type compactMessage struct {
	Info struct {
		messageInfo
		Model modelRef `json:"model"`
		modelRef
		Finish string `json:"finish"`
	} `json:"info"`
	Parts []struct {
		Type string `json:"type"`
	} `json:"parts"`
}

// compactHistory needs only the tail: it identifies the actual model when
// the session uses the server default and fences off historical summaries.
func (s *session) compactHistory(ctx context.Context) ([]compactMessage, error) {
	var messages []compactMessage
	err := s.srv.call(ctx, http.MethodGet, sprintfPath("/session/%s/message", s.id)+"?limit=8", nil, &messages)
	return messages, err
}

func (s *session) Compact(ctx context.Context) (result provider.Compaction) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	history, err := s.compactHistory(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return provider.Compaction{State: provider.CompactCancelled}
		}
		return provider.Compaction{State: provider.CompactFailed}
	}
	if len(history) == 0 {
		return provider.Compaction{State: provider.CompactSkipped}
	}
	model := s.model
	old := make(map[string]bool)
	for i := len(history) - 1; i >= 0; i-- {
		info := history[i].Info
		old[info.ID] = true
		if model.ModelID == "" {
			if info.Model.ModelID != "" {
				model = info.Model
			} else {
				model = info.modelRef
			}
		}
	}
	if model.ProviderID == "" || model.ModelID == "" {
		return provider.Compaction{State: provider.CompactUnsupported}
	}
	run := &compactRun{old: old, idle: make(chan struct{}, 1)}
	s.mu.Lock()
	s.compact = run
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.compact = nil
		var t activeTurn
		if run.usage != nil {
			// One summary can have many cumulative snapshots. Checkpoint the
			// last one under a stable key, including after an SSE gap.
			s.observeUsage(&t, partKey{run.message, "summary"}, run.usage)
		}
		s.mu.Unlock()
		if t.reported {
			s.checkpointSteps(&t)
		}
		result.UsagePartial = t.partial || !t.reported
		if t.reported {
			result.Usage = map[string]provider.TokenUsage{"default": t.usage}
			s.mu.Lock()
			provider.AddUsage(s.cumUsage, result.Usage)
			s.mu.Unlock()
		}
	}()

	var accepted bool
	err = s.srv.request(ctx, http.MethodPost, sprintfPath("/session/%s/summarize", s.id), map[string]any{
		"providerID": model.ProviderID, "modelID": model.ModelID, "auto": false,
	}, &accepted)
	if err != nil || !accepted {
		var h *httpError
		if err == nil || errors.As(err, &h) {
			return provider.Compaction{State: provider.CompactFailed}
		}
		s.halt()
		if ctx.Err() != nil {
			return provider.Compaction{State: provider.CompactCancelled}
		}
		return provider.Compaction{State: provider.CompactUnknown}
	}

	// A receipt alone is insufficient. If SSE missed the boundary, require
	// an idle session and a fresh compaction request with a finished summary.
	for {
		select {
		case <-run.idle:
			s.mu.Lock()
			state := run.state
			s.mu.Unlock()
			if state == "" {
				state = provider.CompactCompleted
			}
			return provider.Compaction{State: state}
		case <-ctx.Done():
			s.halt()
			return provider.Compaction{State: provider.CompactCancelled}
		case <-s.done:
			return provider.Compaction{State: provider.CompactUnknown}
		case <-time.After(time.Second):
			busy, children, err := s.running(ctx)
			if err != nil || busy || len(children) > 0 {
				continue
			}
			return provider.Compaction{State: s.recoverCompact(ctx, run)}
		}
	}
}

func (r *compactRun) measure(info messageInfo) {
	if info.ID != "" && info.Tokens != nil && (r.message == "" || r.message == info.ID) {
		r.message, r.usage = info.ID, info.Tokens
	}
}

func (s *session) recoverCompact(ctx context.Context, run *compactRun) provider.CompactState {
	history, err := s.compactHistory(ctx)
	if err != nil {
		return provider.CompactUnknown
	}
	requests := make(map[string]bool)
	for _, m := range history {
		info := m.Info
		if run.old[info.ID] || info.ID == "" {
			continue
		}
		if info.Role == "user" {
			for _, p := range m.Parts {
				if p.Type == "compaction" {
					requests[info.ID] = true
				}
			}
		}
		if info.Role == "assistant" && string(info.Summary) == "true" && requests[info.ParentID] {
			s.mu.Lock()
			run.measure(info.messageInfo)
			s.mu.Unlock()
			if info.Error != nil {
				return provider.CompactFailed
			}
			if info.Finish == "stop" {
				return provider.CompactCompleted
			}
		}
	}
	return provider.CompactUnknown
}
