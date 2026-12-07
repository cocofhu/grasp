// Package sharestatus adds share-link summaries to the inbox's own items.
package sharestatus

import (
	"context"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
)

func Attach(ctx context.Context, shares shareapi.InboxStatusReader, items []any) {
	if shares == nil || len(items) == 0 {
		return
	}
	var keys []shareapi.InboxKey
	var targets []shareapi.InboxTarget
	var positions []int
	seen := make(map[shareapi.InboxKey]bool)
	for i, item := range items {
		target, eligible, ok := targetForItem(item)
		if !ok {
			continue
		}
		if eligible && !seen[target.Key] {
			keys = append(keys, target.Key)
			seen[target.Key] = true
		}
		targets = append(targets, target)
		positions = append(positions, i)
	}
	for i, status := range shares.InboxStatuses(ctx, keys, targets) {
		index := positions[i]
		summary := &services.GateShareInboxStatus{
			State:            string(status.State),
			TTLTier:          status.TTLTier,
			PermissionPreset: status.PermissionPreset,
			ExpiresAt:        status.ExpiresAt,
			RemainingSec:     status.RemainingSec,
			UsedAt:           status.UsedAt,
			RevokedAt:        status.RevokedAt,
			CanCreate:        status.CanCreate,
			CanManage:        status.CanManage,
			HasPass:          status.HasPass,
			HasFail:          status.HasFail,
		}
		switch item := items[index].(type) {
		case services.GateInboxItem:
			item.ShareLink = summary
			items[index] = item
		case services.ClarifyInboxItem:
			item.ShareLink = summary
			items[index] = item
		}
	}
}

func targetForItem(item any) (target shareapi.InboxTarget, eligible, ok bool) {
	switch entry := item.(type) {
	case services.GateInboxItem:
		return shareapi.InboxTarget{
			Key:     shareapi.InboxKey{RunID: entry.RunID, NodeID: entry.NodeID, Iteration: entry.Iteration},
			Actions: entry.Actions,
		}, entry.Type == models.InboxItemTypeGate, true
	case services.ClarifyInboxItem:
		if entry.State != models.InboxConversationStateStarting &&
			(entry.Kind == models.ConversationKindReview || entry.Kind == models.ConversationKindClarify) {
			return shareapi.InboxTarget{
				Key:    shareapi.InboxKey{RunID: entry.RunID, NodeID: entry.NodeID, Iteration: entry.Iteration},
				Review: true, Done: entry.Done,
			}, true, true
		}
	}
	return shareapi.InboxTarget{}, false, false
}
