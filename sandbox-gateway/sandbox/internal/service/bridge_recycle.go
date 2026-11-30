package service

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"backend/internal/agents"
	"backend/internal/provider"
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
func (b *Bridge) recycleStaleAgent() {
	b.mu.Lock()
	open := openedSession{sess: b.sess, at: b.sessOpened, thaw: b.sessThaw, config: b.sessConfig, toolsGen: b.sessToolsGen, announcedToolsGen: b.toolsGen}
	b.mu.Unlock()
	sess := open.sess
	why := b.staleReason(open)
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
	log.Printf("acp: %s，回合前重建 Agent 进程并接回会话 %s", why, sess.SessionID())
	next, err := b.replaceLocked(sess)
	if err != nil {
		// The old process is gone and its watcher no longer owns the chat,
		// so the queue and the notice are left to this path.
		log.Printf("acp: 重建 Agent 进程失败: %v", err)
		b.enqueueMu.Lock()
		b.clearPromptQueue()
		b.enqueueMu.Unlock()
		b.BroadcastQueueState()
		b.broadcastAgentExitDebounced("Agent 进程重建失败。 请重新连接 Agent 后继续。")
		return
	}
	b.Broadcast(b.ConnectedPayload(next))
}

// openedSession is what the bridge recorded when sess opened, next to the
// MCP tool-list generation announced since.
type openedSession struct {
	sess              provider.Session
	at                time.Time
	thaw              int64
	config            string
	toolsGen          int64
	announcedToolsGen int64
}

// staleReason says why the session should be replaced, or "" to keep it.
func (b *Bridge) staleReason(o openedSession) string {
	if !sessionUsable(o.sess) || b.agent().Transport() == provider.OneShot || resumePointer(o.sess) == "" {
		return ""
	}
	if thawCount() != o.thaw {
		return "沙箱从休眠中恢复"
	}
	if b.maxAgentAge > 0 && !o.at.IsZero() && time.Since(o.at) >= b.maxAgentAge {
		return fmt.Sprintf("Agent 进程已运行超过 %s", b.maxAgentAge)
	}
	if configStamp(o.sess) != o.config {
		return "Agent 的登录或配置文件已更新"
	}
	if o.announcedToolsGen != o.toolsGen && loadsToolsAtStart(o.sess) {
		return "MCP 服务的工具列表已变化"
	}
	return ""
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
			log.Printf("acp: 检测到沙箱曾被冻结（墙上时间比单调时钟多走了 %s）", now.Round(0).Sub(last.Round(0))-now.Sub(last))
		}
		last = now
	}
}

// froze reports whether the wall clock ran ahead of the monotonic clock by
// more than thawGap over one probe.
func froze(monotonic, wall time.Duration) bool {
	return wall-monotonic > thawGap
}
