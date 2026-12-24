package reporting

import (
	"context"

	"gorm.io/gorm"

	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

type ConversationTaskInfo struct {
	Usage ConversationTaskUsage `json:"usage"`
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
func ReadConversationTask(ctx context.Context, db *gorm.DB, sessionID, userID string) (ConversationTaskInfo, error) {
	usage, err := conversationTaskUsage(db.WithContext(ctx), sessionID)
	return ConversationTaskInfo{Usage: usage}, err
}

func conversationTaskUsage(db *gorm.DB, id string) (ConversationTaskUsage, error) {
	ledgerUsage, err := ledgerqueries.SessionReaderFor(db).SessionUsage(db.Statement.Context, id)
	if err != nil {
		return ConversationTaskUsage{}, err
	}

	pricing := LoadTokenPricing(db)
	alias := pricingconfig.UnknownModelAlias(db)
	usage := ConversationTaskUsage{Currency: pricing.Currency, Incomplete: ledgerUsage.Incomplete > 0}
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
		amount, priced := pricing.Cost(rebucketGlobalModelKey(key, alias), part)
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
	return usage, nil
}
