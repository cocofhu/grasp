package stats

import (
	"context"

	"github.com/cocofhu/grasp/plugins/usage/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type ConversationTaskInfo struct {
	ProjectUsage *ConversationTaskUsage `json:"projectUsage,omitempty"`
	Usage        ConversationTaskUsage  `json:"usage"`
}

type ConversationTaskUsage struct {
	tokens.TokenUsage
	Total         int64                    `json:"total"`
	Reported      bool                     `json:"reported"`
	Incomplete    bool                     `json:"incomplete"`
	ByModel       tokens.TokenUsageByModel `json:"byModel,omitempty"`
	Cost          *float64                 `json:"cost,omitempty"`
	Currency      string                   `json:"currency"`
	UnpricedTotal int64                    `json:"unpricedTotal,omitempty"`
}

// ReadConversationTask summarizes an authorized session across its sandboxes.
func ReadConversationTask(ctx context.Context, ledger api.SessionReader, settings pricing.Settings, sessionID string) (ConversationTaskInfo, error) {
	ledgerUsage, err := ledger.SessionUsage(ctx, sessionID)
	if err != nil {
		return ConversationTaskInfo{}, err
	}

	return ConversationTaskInfo{Usage: SummarizeUsage(ledgerUsage, settings)}, nil
}

// SummarizeUsage applies the same pricing and completeness rules to both scopes.
func SummarizeUsage(ledgerUsage api.UsageByModel, settings pricing.Settings) ConversationTaskUsage {
	prices := pricing.Load(settings)
	alias := pricing.ResolveUnknownModelDisplayName(settings.UnknownModelAlias())
	usage := ConversationTaskUsage{Currency: prices.Currency, Incomplete: ledgerUsage.Incomplete > 0}
	var cost float64
	for _, model := range ledgerUsage.Buckets {
		bucket := tokens.ModelTokenUsage{
			InputTokens: model.InputTokens, OutputTokens: model.OutputTokens,
			CacheReadTokens: model.CacheReadTokens, CacheWriteTokens: model.CacheWriteTokens,
			Source: tokens.ModelTokenUsageSource(model.Source), Filled: model.Filled,
		}
		part := bucket.AsTokenUsage()
		tokens.AddTokenUsage(&usage.TokenUsage, &part)
		total := part.Total()
		if total == 0 {
			continue
		}
		key := model.ModelKey
		switch {
		case tokens.IsWeakModelKey(key) || key == tokens.TokenUsageModelUnknown:
			key = tokens.TokenUsageModelUnknown
			bucket.Source, bucket.Filled = tokens.TokenUsageSourceUnknown, false
		case bucket.Filled:
			bucket.Source = tokens.TokenUsageSourceBridge
		}
		usage.ByModel = tokens.AddTokenUsageByModel(usage.ByModel, tokens.TokenUsageByModel{key: bucket})
		amount, priced := prices.Cost(pricing.ModelKey(key, alias), part)
		if !priced {
			usage.UnpricedTotal += total
			continue
		}
		cost += amount
	}
	usage.Total = usage.TokenUsage.Total()
	usage.Reported = ledgerUsage.Reported > 0 || usage.Total > 0
	if usage.Total > usage.UnpricedTotal || (usage.Reported && !usage.Incomplete && usage.Total == 0) {
		usage.Cost = &cost
	}
	return usage
}
