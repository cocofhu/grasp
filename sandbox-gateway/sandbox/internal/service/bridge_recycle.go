package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"backend/internal/agents"
	"backend/internal/i18n"
	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
)

const (
	// defaultAgentMaxAge bounds how long one long-lived Agent process serves a
	// chat before it is replaced between turns.
	defaultAgentMaxAge = 6 * time.Hour
	envAgentMaxAge     = "SANDBOX_AGENT_MAX_AGE"

	thawProbeEvery = 5 * time.Second
	// thawGap is how far the wall clock must run ahead of the monotonic clock
	// to count as a freeze; smaller steps are ordinary clock adjustment.
	thawGap = 30 * time.Second
)

func agentMaxAgeFromEnv() time.Duration {
	return parseTurnLimit(os.Getenv(envAgentMaxAge), defaultAgentMaxAge)
}

// agent is the provider this chat opens sessions with.
func (b *Bridge) agent() provider.Provider {
	if b.agentProvider != nil {
		return b.agentProvider
	}
	return agents.Current()
}

// recycleStaleAgent replaces a long-lived Agent process before the next turn
// when it may hold dead connections (the sandbox was frozen since it started),
// has served longer than maxAgentAge, or no longer matches the files or MCP
// tools it read at start. Only Agents that resume their native session are
// recycled: for the others a new process would lose the conversation.
func (b *Bridge) recycleStaleAgent(compact bool) {
	b.mu.Lock()
	open := openedSession{sess: b.sess, at: b.sessOpened, thaw: b.sessThaw, config: b.sessConfig,
		usedPlatform: b.platformGeneration != 0 && b.platformGeneration == b.agentGeneration}
	b.mu.Unlock()
	sess := open.sess
	why := b.rebuildReason(open, compact)
	if why == "" {
		return
	}
	b.ensureMu.Lock()
	defer b.ensureMu.Unlock()
	b.turnMu.Lock()
	b.mu.Lock()
	current := b.sess == sess
	b.mu.Unlock()
	if b.activeTurn != nil || b.recycling || !current {
		b.turnMu.Unlock()
		return
	}
	b.recycling = true
	b.turnMu.Unlock()
	defer func() {
		b.turnMu.Lock()
		b.recycling = false
		b.turnMu.Unlock()
	}()
	log.Printf("acp: %s; rebuilding the Agent process before the turn and resuming session %s", why, sess.SessionID())
	next, err := b.replaceBeforePromptLocked(open)
	if err != nil {
		// The old process is gone and its watcher no longer owns the chat,
		// so the queue and the notice are left to this path.
		log.Printf("acp: rebuilding the Agent process failed: %v", err)
		b.enqueueMu.Lock()
		b.clearPromptQueue()
		b.enqueueMu.Unlock()
		b.BroadcastQueueState()
		b.broadcastAgentExitDebounced(i18n.T(i18n.AgentRebuildFailed))
		return
	}
	b.Broadcast(b.ConnectedPayload(next))
}

// The pump still owns recycling and ensureMu. Retry only Open, before
// reservation, platform activation or prompt delivery. If it fails again,
// fence just that unsent head so observe can settle it without a new send.
// Each remaining head gets its own attempt on the original native session.
func (b *Bridge) replaceBeforePromptLocked(open openedSession) (provider.Session, error) {
	next, err := b.replaceLocked(open.sess)
	for err != nil && open.usedPlatform && b.pendingRebuild != nil {
		b.queueMu.Lock()
		if len(b.promptQueue) == 0 || !link.IsTurnOperation(b.promptQueue[0].OpID) {
			b.queueMu.Unlock()
			b.pendingRebuild.refreshPlatform = true
			return nil, err
		}
		op := b.promptQueue[0].OpID
		b.queueMu.Unlock()
		log.Printf("acp: platform refresh failed before prompt delivery, retrying: %v", err)
		next, err = b.resumeRebuildLocked(*b.pendingRebuild)
		if err == nil {
			return next, nil
		}
		b.enqueueMu.Lock()
		if b.removeQueuedPrompt(op) {
			b.admittedOps[op] = false
		}
		b.enqueueMu.Unlock()
	}
	return next, err
}

// openedSession is what the bridge recorded when sess opened.
type openedSession struct {
	sess         provider.Session
	at           time.Time
	thaw         int64
	config       string
	usedPlatform bool
}

// Each rule returns a reason to rebuild, or lets the next rule decide.
// Run them before reservation, without locks. Grant activation and prompt
// delivery are separate and happen only after admission.
type reuseCheck func(openedSession) string

func (b *Bridge) rebuildReason(o openedSession, compact bool) string {
	if !sessionUsable(o.sess) || b.agent().Transport() == provider.OneShot || resumePointer(o.sess) == "" {
		return ""
	}
	checks := []reuseCheck{b.checkProcessLifetime, checkAgentConfig}
	// The queue pump also runs at turn end. Probe only for a new admission.
	if b.hasQueuedPrompt() {
		if !compact {
			checks = append(checks, checkPlatformBinding)
		}
		checks = append(checks, checkAgentHealth)
	}
	for _, check := range checks {
		if why := check(o); why != "" {
			return why
		}
	}
	return ""
}

func (b *Bridge) checkProcessLifetime(o openedSession) string {
	if thawCount() != o.thaw {
		return i18n.T(i18n.RecycleResumed)
	}
	if b.maxAgentAge > 0 && !o.at.IsZero() && time.Since(o.at) >= b.maxAgentAge {
		return i18n.T(i18n.RecycleLongRunning, b.maxAgentAge)
	}
	return ""
}

func checkAgentConfig(o openedSession) string {
	if configStamp(o.sess) != o.config {
		return i18n.T(i18n.RecycleAuthChanged)
	}
	return ""
}

func checkPlatformBinding(o openedSession) string {
	// A turn-scoped adapter refreshes its grant at admission. A persistent
	// stdio pipe must die with its process. Compaction needs neither.
	if o.usedPlatform && !o.sess.Capabilities().TurnScopedTools {
		return "the previous prompt's platform stdio binding expired"
	}
	return ""
}

func checkAgentHealth(o openedSession) string {
	if p, ok := o.sess.(provider.SessionProber); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if p.Probe(ctx) != nil {
			return i18n.T(i18n.RecycleUnresponsive)
		}
	}
	return ""
}

func (b *Bridge) hasQueuedPrompt() bool {
	b.queueMu.Lock()
	defer b.queueMu.Unlock()
	return len(b.promptQueue) != 0
}

// configStamp identifies the content of the files a session read at start;
// it is empty for sessions that re-read their configuration on their own.
func configStamp(sess provider.Session) string {
	r, ok := sess.(provider.ConfigReader)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, path := range r.ConfigFiles() {
		b.WriteString(path)
		if st, err := os.Stat(path); err == nil {
			fmt.Fprintf(&b, ":%d:%d", st.Size(), st.ModTime().UnixNano())
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// thaws counts the times this sandbox was frozen and resumed (an E2B pause)
// while the bridge ran. A frozen guest does not advance its monotonic clock,
// and the wall clock is set forward on resume, so a gap between the two
// marks a freeze.
var (
	thaws         atomic.Int64
	thawWatchOnce sync.Once
)

func thawCount() int64 {
	thawWatchOnce.Do(func() { go watchThaws(thawProbeEvery) })
	return thaws.Load()
}

func watchThaws(every time.Duration) {
	last := time.Now()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for now := range tick.C {
		if froze(now.Sub(last), now.Round(0).Sub(last.Round(0))) {
			thaws.Add(1)
			log.Printf("acp: the sandbox was frozen (wall time ran %s ahead of the monotonic clock)", now.Round(0).Sub(last.Round(0))-now.Sub(last))
		}
		last = now
	}
}

// froze reports whether the wall clock ran ahead of the monotonic clock by
// more than thawGap over one probe.
func froze(monotonic, wall time.Duration) bool {
	return wall-monotonic > thawGap
}
