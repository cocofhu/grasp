package oneshot

import "backend/internal/provider"

type sessionLedger struct {
	provider.UsageLedger[sessionBaseline]
}

type sessionBaseline struct {
	// Models is the last per-model running total the CLI reported.
	Models map[string]provider.TokenUsage `json:"models,omitempty"`
	// Partial holds already charged samples not yet matched to an increase
	// in the corresponding model's cumulative native counters.
	Partial map[string]provider.TokenUsage `json:"partial,omitempty"`
	// Flat is the flat counter plus usage already reported on partial turns.
	Flat provider.TokenUsage `json:"flat"`
}

func (l *sessionLedger) recordPartial(dir, session string, usage map[string]provider.TokenUsage) {
	if session == "" || len(usage) == 0 {
		return
	}
	b, unlock := l.Lock(dir, session)
	defer unlock()
	if b.Partial == nil {
		b.Partial = make(map[string]provider.TokenUsage)
	}
	provider.AddUsage(b.Partial, usage)
	provider.SaveUsageBaseline(dir, session, b)
}

// modelDelta credits previously measured partial turns against the next
// increase per model and bucket. A replay or a delayed total may cover only
// some of those samples. Keep the remainder until the counters catch up.
func (l *sessionLedger) modelDelta(dir, session string, current map[string]provider.TokenUsage) (map[string]provider.TokenUsage, bool) {
	if session == "" {
		return current, false
	}
	b, unlock := l.Lock(dir, session)
	defer unlock()
	if b.Models == nil {
		b.Models = make(map[string]provider.TokenUsage)
	}
	delta := make(map[string]provider.TokenUsage, len(current))
	var reset bool
	for model, u := range current {
		previous := b.Models[model]
		b.Models[model] = u
		if u.InputTokens < previous.InputTokens || u.OutputTokens < previous.OutputTokens || u.CacheReadTokens < previous.CacheReadTokens || u.CacheWriteTokens < previous.CacheWriteTokens {
			// The CLI restarted this model's total. Retain its new
			// measurement and flag the discontinuity.
			reset = true
			delta[model] = u
			delete(b.Partial, model)
			continue
		}
		increase := minusUsage(u, previous)
		pending := b.Partial[model]
		delta[model] = minusUsage(increase, pending)
		if remaining := minusUsage(pending, increase); remaining != (provider.TokenUsage{}) {
			b.Partial[model] = remaining
		} else {
			delete(b.Partial, model)
		}
	}
	saved := provider.SaveUsageBaseline(dir, session, b)
	return delta, reset || !saved || len(b.Partial) != 0
}

// reconcileFlat reconciles process-local model buckets against a flat
// native-session counter. The baseline includes already reported partial
// turns, so a later cumulative snapshot cannot ledger those failed/cancelled
// attempts a second time.
func (l *sessionLedger) reconcileFlat(dir, session string, current *provider.TokenUsage, usage map[string]provider.TokenUsage) (map[string]provider.TokenUsage, bool) {
	previous := provider.TokenUsage{}
	var b *sessionBaseline
	if session != "" {
		var unlock func()
		b, unlock = l.Lock(dir, session)
		defer unlock()
		previous = b.Flat
	}
	known := sumUsage(usage)
	var uncertain bool
	if current != nil {
		if current.InputTokens < previous.InputTokens || current.OutputTokens < previous.OutputTokens || current.CacheReadTokens < previous.CacheReadTokens || current.CacheWriteTokens < previous.CacheWriteTokens {
			previous = provider.TokenUsage{}
			uncertain = true
		}
		delta := provider.TokenUsage{
			InputTokens:      current.InputTokens - previous.InputTokens,
			OutputTokens:     current.OutputTokens - previous.OutputTokens,
			CacheReadTokens:  current.CacheReadTokens - previous.CacheReadTokens,
			CacheWriteTokens: current.CacheWriteTokens - previous.CacheWriteTokens,
		}
		missing := provider.TokenUsage{
			InputTokens:      max(delta.InputTokens-known.InputTokens, 0),
			OutputTokens:     max(delta.OutputTokens-known.OutputTokens, 0),
			CacheReadTokens:  max(delta.CacheReadTokens-known.CacheReadTokens, 0),
			CacheWriteTokens: max(delta.CacheWriteTokens-known.CacheWriteTokens, 0),
		}
		if missing != (provider.TokenUsage{}) {
			uncertain = uncertain || len(usage) > 0
			if usage == nil {
				usage = map[string]provider.TokenUsage{}
			}
			usage["default"] = usage["default"].Plus(missing)
		}
		uncertain = uncertain || known.InputTokens > delta.InputTokens || known.OutputTokens > delta.OutputTokens || known.CacheReadTokens > delta.CacheReadTokens || known.CacheWriteTokens > delta.CacheWriteTokens
		if len(usage) == 0 {
			usage = map[string]provider.TokenUsage{"default": {}}
		}
	}
	if b != nil {
		b.Flat = previous.Plus(sumUsage(usage))
		provider.SaveUsageBaseline(dir, session, b)
	}
	return usage, uncertain
}
