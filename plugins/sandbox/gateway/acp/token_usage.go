package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// UsageStatus describes the actual turn, including failures with no reply text.
func (r *ChatResult) UsageStatus(err error) tokens.TokenLedgerStatus {
	if errors.Is(err, context.Canceled) || r.StopReason == acpStopCancelled {
		return tokens.TokenLedgerStatusCancelled
	}
	if err != nil || r.Failed || r.Interrupted || strings.TrimSpace(r.ErrorText) != "" {
		return tokens.TokenLedgerStatusFailed
	}
	return tokens.TokenLedgerStatusOK
}

// MergeAttemptUsage keeps the final attempt's content and outcome, while
// retaining consumption from earlier attempts (including an empty final error).
func MergeAttemptUsage(previous, current *ChatResult) *ChatResult {
	if previous == nil || previous.Usage == nil || current != nil && previous.OpID != "" && previous.OpID == current.OpID {
		return current
	}
	if current == nil {
		current = &ChatResult{}
	}
	current.Usage = tokens.AddTokenUsage(tokens.CloneTokenUsage(previous.Usage), current.Usage)
	current.UsageByModel = tokens.AddTokenUsageByModel(tokens.CloneTokenUsageByModel(previous.UsageByModel), current.UsageByModel)
	current.UsagePartial = current.UsagePartial || previous.UsagePartial
	return current
}

// parsePromptDoneUsage parses prompt_done.usage (map[modelID]TokenUsage),
// optionally backfills weak keys (default/unknown/empty) onto bridgeModel when
// non-empty, and returns the component total plus per-model buckets.
//
// Returns (nil, nil) when raw is empty/null or unparseable. Returns a non-nil
// total (incl. all-zero) whenever the usage field is present and parseable so
// callers can distinguish "reported 0" from "not reported". By-model is always
// non-nil when total is non-nil (may be empty for `{}`).
func parsePromptDoneUsage(raw json.RawMessage, bridgeModel string) (*tokens.TokenUsage, tokens.TokenUsageByModel) {
	if len(raw) == 0 || string(raw) == jsonNull {
		return nil, nil
	}
	var byModel map[string]tokens.TokenUsage
	if err := json.Unmarshal(raw, &byModel); err != nil {
		return nil, nil
	}
	bridge := strings.TrimSpace(bridgeModel)
	out := make(tokens.TokenUsageByModel, len(byModel))
	total := &tokens.TokenUsage{}

	for key, u := range byModel {
		if !u.Valid() {
			return nil, nil
		}
		modelKey, source, filled := resolveModelBucket(key, bridge)
		existing, ok := out[modelKey]
		if !ok {
			existing = tokens.ModelTokenUsage{Source: source, Filled: filled}
		} else {
			existing.Filled = existing.Filled || filled
			existing.Source = mergeParsedSource(existing.Source, source, existing.Filled)
		}
		existing.InputTokens += u.InputTokens
		existing.OutputTokens += u.OutputTokens
		existing.CacheReadTokens += u.CacheReadTokens
		existing.CacheWriteTokens += u.CacheWriteTokens
		out[modelKey] = existing

		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		total.CacheReadTokens += u.CacheReadTokens
		total.CacheWriteTokens += u.CacheWriteTokens
	}
	if !total.Valid() {
		return nil, nil
	}
	return total, out
}

// resolveModelBucket maps an upstream key to the display/persistence bucket.
// Keep explicit model IDs. Weak keys use the bridge when configured and
// the unknown bucket otherwise.
func resolveModelBucket(rawKey, bridge string) (modelKey string, source tokens.ModelTokenUsageSource, filled bool) {
	if tokens.IsWeakModelKey(rawKey) {
		if bridge != "" {
			return bridge, tokens.TokenUsageSourceBridge, true
		}
		return tokens.TokenUsageModelUnknown, tokens.TokenUsageSourceUnknown, false
	}
	return rawKey, tokens.TokenUsageSourceUpstream, false
}

func mergeParsedSource(a, b tokens.ModelTokenUsageSource, filled bool) tokens.ModelTokenUsageSource {
	if filled {
		return tokens.TokenUsageSourceBridge
	}
	if a == tokens.TokenUsageSourceUnknown || b == tokens.TokenUsageSourceUnknown {
		return tokens.TokenUsageSourceUnknown
	}
	if a == tokens.TokenUsageSourceBridge || b == tokens.TokenUsageSourceBridge {
		return tokens.TokenUsageSourceBridge
	}
	if a != tokens.TokenUsageSourceUnset {
		return a
	}
	return b
}
