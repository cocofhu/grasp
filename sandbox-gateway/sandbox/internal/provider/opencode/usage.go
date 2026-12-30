package opencode

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"backend/internal/provider"
)

// Keep a bounded replay window per native session. Only fingerprints of
// message and part IDs are needed across restarts.
const maxStepHistory = 4096

type stepHistory struct {
	Steps []string `json:"steps"`
	seen  map[string]bool
}

func (h *stepHistory) contains(id string) bool {
	if h.seen == nil {
		h.seen = make(map[string]bool, len(h.Steps))
		for _, step := range h.Steps {
			h.seen[step] = true
		}
	}
	return h.seen[id]
}

type finishedStep struct {
	id    string
	usage provider.TokenUsage
}

func (s *session) stepKey() string { return "opencode/" + s.id }

// observeStep runs under s.mu. A later update can supply missing counters,
// so incomplete steps must not reserve an ID.
func (s *session) observeStep(key partKey, v *tokens) {
	s.observeUsage(s.turn, key, v)
}

func (s *session) observeUsage(t *activeTurn, key partKey, v *tokens) {
	if s.id == "" || key.messageID == "" || key.partID == "" || v == nil ||
		v.Input == nil || v.Output == nil || *v.Input < 0 || *v.Output < 0 ||
		v.Reasoning < 0 || v.Cache.Read < 0 || v.Cache.Write < 0 {
		t.partial = true
		return
	}
	s.parts[key] = settledPart
	sum := sha256.Sum256([]byte(strconv.Itoa(len(key.messageID)) + ":" + key.messageID + key.partID))
	id := hex.EncodeToString(sum[:16])
	if s.ledger == nil {
		s.ledger = &provider.UsageLedger[stepHistory]{}
	}
	b, unlock := s.ledger.Lock(s.opts.StateDir, s.stepKey())
	replayed := b.contains(id)
	unlock()
	if replayed {
		return
	}
	u := provider.TokenUsage{
		InputTokens:      *v.Input,
		OutputTokens:     *v.Output + v.Reasoning,
		CacheReadTokens:  v.Cache.Read,
		CacheWriteTokens: v.Cache.Write,
	}
	t.steps = append(t.steps, finishedStep{id: id, usage: u})
	t.usage = t.usage.Plus(u)
	t.reported = true
}

// checkpointSteps commits once per turn outside s.mu. Recheck while holding
// the native session lock in case another engine settled the same steps.
func (s *session) checkpointSteps(t *activeTurn) {
	dir, key := s.opts.StateDir, s.stepKey()
	b, unlock := s.ledger.Lock(dir, key)
	defer unlock()
	t.reported, t.usage = false, provider.TokenUsage{}
	// Without a checkpoint, steps from a resumed session may be replays.
	if len(b.Steps) == 0 && s.opts.ResumeSessionID == s.id {
		t.partial = true
	}
	for _, step := range t.steps {
		if b.contains(step.id) {
			continue
		}
		b.seen[step.id] = true
		b.Steps = append(b.Steps, step.id)
		t.usage = t.usage.Plus(step.usage)
		t.reported = true
	}
	if !t.reported {
		return
	}
	if extra := len(b.Steps) - maxStepHistory; extra > 0 {
		for _, id := range b.Steps[:extra] {
			delete(b.seen, id)
		}
		b.Steps = b.Steps[extra:]
	}
	if !provider.SaveUsageBaseline(dir, key, b) {
		t.partial = true
	}
}
