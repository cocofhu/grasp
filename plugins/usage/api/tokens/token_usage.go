// Package tokens defines measured per-turn usage and model attribution for the ledger.
package tokens

import "math"

// TokenUsage is per-turn LLM token accounting (input/output/cache).
// A nil *TokenUsage means "not reported" (UI shows —); a non-nil value — even
// when every counter is 0 — means the provider explicitly reported usage.
type TokenUsage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// LedgerRecorded marks live usage already submitted per ACP operation.
	// It is process-local: persisted totals keep their existing JSON shape.
	LedgerRecorded bool `json:"-"`
}

// Total returns input+output+cacheRead+cacheWrite.
func (u TokenUsage) Total() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Valid rejects invalid measurements rather than turning them into apparent
// zero usage or allowing negative/overflowed counters to corrupt totals.
func (u TokenUsage) Valid() bool {
	var sum int64
	for _, value := range []int64{u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens} {
		if value < 0 || value > math.MaxInt64-sum {
			return false
		}
		sum += value
	}
	return true
}

// AddTokenUsage returns dst+src component-wise. nil sources are ignored; the
// first non-nil source establishes presence (including an all-zero report).
func AddTokenUsage(dst, src *TokenUsage) *TokenUsage {
	if src == nil {
		return dst
	}
	if dst == nil {
		cp := *src
		return &cp
	}
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheWriteTokens += src.CacheWriteTokens
	dst.LedgerRecorded = dst.LedgerRecorded && src.LedgerRecorded
	return dst
}

// CloneTokenUsage returns a shallow copy, or nil when src is nil.
func CloneTokenUsage(src *TokenUsage) *TokenUsage {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}
