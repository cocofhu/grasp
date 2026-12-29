package codex

import "backend/internal/provider"

// usageSnapshot is a native TokenUsageBreakdown. Absent input/output
// counters must not be mistaken for measured zeros. The native input count
// includes cached input, and output already includes reasoning tokens.
type usageSnapshot struct {
	Input      *int64 `json:"inputTokens"`
	Output     *int64 `json:"outputTokens"`
	CacheRead  int64  `json:"cachedInputTokens"`
	CacheWrite int64  `json:"cacheWriteInputTokens"`
}

func (v usageSnapshot) counters() *provider.TokenUsage {
	if v.Input == nil || v.Output == nil || *v.Output < 0 ||
		v.CacheRead < 0 || v.CacheWrite < 0 || *v.Input < v.CacheRead || *v.Input-v.CacheRead < v.CacheWrite {
		return nil
	}
	return &provider.TokenUsage{
		InputTokens:      *v.Input - v.CacheRead - v.CacheWrite,
		OutputTokens:     *v.Output,
		CacheReadTokens:  v.CacheRead,
		CacheWriteTokens: v.CacheWrite,
	}
}

// threadUsage stores only counters. A nil total means there is no checkpoint.
type threadUsage struct {
	Total *provider.TokenUsage `json:"total"`
}

type turnUsage struct {
	first, latest *provider.TokenUsage
	// initial is the inferred pre-turn total, used only for a thread for
	// which no checkpoint exists.
	initial *provider.TokenUsage
	partial bool
}

// observe keeps the latest monotonic snapshot. Replayed snapshots have no
// effect, and out-of-order counters cannot erase measured consumption.
func (t *turnUsage) observe(total, last usageSnapshot) {
	u := total.counters()
	if u == nil || t.latest != nil && !atLeast(*u, *t.latest) {
		t.partial = true
		return
	}
	if t.first == nil {
		t.first = u
		if request := last.counters(); request != nil && atLeast(*u, *request) {
			base := subtract(*u, *request)
			t.initial = &base
		}
	}
	t.latest = u
}

// settleUsage differences against the last confirmed native total, even
// after a restart or interrupt. An interrupted turn may report exactly the
// previous turn's total and last request under its own new turn ID.
func (s *session) settleUsage(t turnUsage) (map[string]provider.TokenUsage, bool) {
	if t.latest == nil {
		return nil, true
	}
	key := "codex/" + s.threadID
	b, unlock := s.ledger.Lock(s.opts.StateDir, key)
	defer unlock()
	base := b.Total
	if base != nil {
		if !atLeast(*t.latest, *base) {
			// A regression may be a delayed older snapshot. Keep the
			// checkpoint until the thread's counters catch up.
			return nil, true
		}
		t.partial = t.partial || !atLeast(*t.first, *base)
	} else {
		// A new thread can report just one real request. On a resume
		// without a checkpoint the attribution is provisional.
		base = t.initial
		t.partial = t.partial || s.opts.ResumeSessionID == s.threadID
	}
	b.Total = t.latest
	if !provider.SaveUsageBaseline(s.opts.StateDir, key, b) {
		t.partial = true
	}
	if base == nil {
		// No "last" on the initial observation. Only later increases
		// are attributable to this turn.
		if *t.first == *t.latest {
			return nil, true
		}
		base, t.partial = t.first, true
	}
	return map[string]provider.TokenUsage{"default": subtract(*t.latest, *base)}, t.partial
}

func atLeast(a, b provider.TokenUsage) bool {
	return a.InputTokens >= b.InputTokens && a.OutputTokens >= b.OutputTokens &&
		a.CacheReadTokens >= b.CacheReadTokens && a.CacheWriteTokens >= b.CacheWriteTokens
}

func subtract(a, b provider.TokenUsage) provider.TokenUsage {
	return provider.TokenUsage{
		InputTokens:      a.InputTokens - b.InputTokens,
		OutputTokens:     a.OutputTokens - b.OutputTokens,
		CacheReadTokens:  a.CacheReadTokens - b.CacheReadTokens,
		CacheWriteTokens: a.CacheWriteTokens - b.CacheWriteTokens,
	}
}
