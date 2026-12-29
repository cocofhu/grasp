package managed

import (
	"slices"
	"time"

	"github.com/cocofhu/grasp/link"
)

const (
	previousLogLimit = 3
	logRetention     = time.Hour
)

type savedLog struct {
	run     link.ManagedRun
	expires time.Time
	log     *tail
}

func newRun(in link.ManagedRequest, prior *run, now time.Time) *run {
	next := &run{id: in.RunID, rev: in.Revision, done: make(chan struct{}), log: &tail{}}
	// Every launch and every definition edit advances the revision. A gap
	// means an intervening edit or a missing receipt. Never carry private
	// output across that boundary, even when the command looks identical.
	if prior == nil || prior.rev+1 != in.Revision {
		return next
	}
	prior.dropExpired(now)
	if prior.log == nil {
		return next
	}
	next.previous = append(next.previous, savedLog{
		run:     link.ManagedRun{RunID: prior.id, Version: prior.rev},
		expires: prior.expires,
		log:     prior.log,
	})
	next.previous = append(next.previous, prior.previous[:min(previousLogLimit-1, len(prior.previous))]...)
	return next
}

func (r *run) dropExpired(now time.Time) {
	if !r.expires.IsZero() && !r.expires.After(now) {
		r.log = nil
	}
	r.previous = slices.DeleteFunc(r.previous, func(p savedLog) bool { return !p.expires.After(now) })
}

func (r *run) describeLogs(in link.ManagedRequest, res *link.ManagedResult, now time.Time) {
	r.dropExpired(now)
	selected := r.log
	if in.LogRunID != "" && in.LogRunID != r.id {
		selected = nil
	}
	for _, prev := range r.previous {
		res.RecentRuns = append(res.RecentRuns, prev.run)
		if prev.run.RunID == in.LogRunID {
			selected = prev.log
		}
	}
	if !in.Logs {
		return
	}
	res.LogRunID = in.LogRunID
	if selected == nil {
		res.Gap = true
		return
	}
	res.Log, res.Next, res.Gap = selected.read(in.Cursor)
}

// Clean up inactive services without requiring a viewer. The run ID and
// revision remain in place to fence late launch and stop requests.
func (m *Manager) expireLogs() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case now := <-tick.C:
			m.mu.Lock()
			for _, r := range m.runs {
				r.dropExpired(now)
			}
			m.mu.Unlock()
		}
	}
}
