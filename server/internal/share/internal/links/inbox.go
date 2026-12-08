package gateshare

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"
)

// InboxKey identifies the run visit addressed by an inbox item.
type InboxKey struct {
	RunID     string
	NodeID    string
	Iteration int
}

// InboxTarget provides the item facts needed to compute its link status.
type InboxTarget struct {
	Key     InboxKey
	Review  bool
	Done    bool
	Actions []models.GateAction
}

// InboxStatuses uses the eligible keys to load links and runs, then returns
// one status per target in target order. With no eligible keys it returns nil.
func (s *Service) InboxStatuses(ctx context.Context, keys []InboxKey, targets []InboxTarget) []InboxShareStatus {
	if s == nil || s.db.For(ctx) == nil || len(keys) == 0 {
		return nil
	}
	runIDs := make([]string, 0, len(keys))
	runSeen := map[string]struct{}{}
	for _, key := range keys {
		if _, ok := runSeen[key.RunID]; ok {
			continue
		}
		runSeen[key.RunID] = struct{}{}
		runIDs = append(runIDs, key.RunID)
	}
	var links []sharestore.GateShareLink
	s.db.For(ctx).Where("run_id IN ?", runIDs).Order("created_at desc").Find(&links)
	latest := map[InboxKey]*sharestore.GateShareLink{}
	for i := range links {
		key := InboxKey{RunID: links[i].RunID, NodeID: links[i].NodeID, Iteration: links[i].Iteration}
		if _, ok := latest[key]; !ok {
			latest[key] = &links[i]
		}
	}
	runs, _ := s.runs.Runs(ctx, runIDs)
	runByID := map[string]sharefacts.Run{}
	for _, run := range runs {
		runByID[run.ID] = run
	}
	now := time.Now()
	statuses := make([]InboxShareStatus, len(targets))
	for i, target := range targets {
		link := latest[target.Key]
		run := runByID[target.Key.RunID]
		if target.Review {
			statuses[i] = s.statusFromReview(link, target.Done, run, now)
		} else {
			statuses[i] = s.statusFrom(link, sharefacts.Gate{Actions: target.Actions}, run, now)
		}
	}
	return statuses
}
