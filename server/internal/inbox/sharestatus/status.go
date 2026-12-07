// Package sharestatus adds share-link summaries to the inbox's own items.
package sharestatus

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/cocofhu/grasp/internal/share/compat/gateshare"
)

func Attach(shares *gateshare.Service, items []any) {
	if shares == nil || len(items) == 0 {
		return
	}
	var keys []gateshare.InboxKey
	var targets []gateshare.InboxTarget
	var positions []int
	seen := make(map[gateshare.InboxKey]bool)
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
	for i, status := range shares.InboxStatuses(keys, targets) {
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

func targetForItem(item any) (target gateshare.InboxTarget, eligible, ok bool) {
	switch entry := item.(type) {
	case services.GateInboxItem:
		return gateshare.InboxTarget{
			Key:     gateshare.InboxKey{RunID: entry.RunID, NodeID: entry.NodeID, Iteration: entry.Iteration},
			Actions: entry.Actions,
		}, entry.Type == models.InboxItemTypeGate, true
	case services.ClarifyInboxItem:
		if entry.State != models.InboxConversationStateStarting &&
			(entry.Kind == models.ConversationKindReview || entry.Kind == models.ConversationKindClarify) {
			return gateshare.InboxTarget{
				Key:    gateshare.InboxKey{RunID: entry.RunID, NodeID: entry.NodeID, Iteration: entry.Iteration},
				Review: true, Done: entry.Done,
			}, true, true
		}
	}
	return gateshare.InboxTarget{}, false, false
}
