package projectchat

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cocofhu/grasp/link"
)

func chatIdleTimeout() time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("SANDBOX_CHAT_IDLE_TIMEOUT")))
	if err != nil || d < time.Second {
		return 10 * time.Minute
	}
	return d
}

// acquire pins a request before the worker can be removed for idleness.
// The control WebSocket may outlive a turn. Only its initial connection
// counts as activity. Released channels also leave the Worker eligible
// for reclamation. Each subsequent bind refreshes the idle clock.
func (m *Manager) acquire(id string, req *http.Request) (*worker, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.chats[id]
	if w == nil || w.exited() {
		return w, nil
	}
	if gen := req.Header.Get(generationHeader); gen != "" && gen != w.generation {
		return w, nil
	}
	switch req.URL.Path {
	case "/ws":
		w.idleSince = time.Time{}
		return w, nil
	case link.TurnStartPath, link.TurnObservePath, "/api/model":
		w.idleSince = time.Time{}
	}
	if reusableStart(req) {
		return w, nil
	}
	w.requests++
	return w, func() {
		m.mu.Lock()
		w.requests--
		m.mu.Unlock()
	}
}

// A watcher belongs to one incarnation. A stale watcher must never remove
// a new worker installed under the same chat ID.
func (m *Manager) watchIdle(id string, w *worker) {
	ticker := time.NewTicker(min(30*time.Second, max(time.Second, m.idleTimeout/5)))
	defer ticker.Stop()
	for {
		select {
		case <-w.done:
			m.mu.Lock()
			if m.chats[id] == w {
				delete(m.chats, id)
			}
			m.mu.Unlock()
			return
		case <-ticker.C:
			m.checkIdle(id, w)
		}
	}
}

func (w *worker) releasable() bool {
	if w.platform.pin() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var result struct {
		Releasable bool `json:"releasable"`
	}
	if err := w.probe(ctx, ActivityPath+"?idle=1", &result); err != nil || !result.Releasable {
		return false
	}
	busy, err := workerJobs(w.cmd.Process.Pid)
	return err == nil && !busy
}

func (m *Manager) checkIdle(id string, w *worker) {
	m.mu.RLock()
	eligible := m.chats[id] == w && w.requests == 0 && m.changing[id] == nil
	m.mu.RUnlock()
	if !eligible {
		return
	}
	// Probe without holding the registry or delaying a new bind. A busy
	// worker or an inconclusive probe breaks the continuous idle window.
	ready := w.releasable()
	m.mu.Lock()
	if !ready {
		w.idleSince = time.Time{}
		m.mu.Unlock()
		return
	}
	if w.requests != 0 || m.changing[id] != nil {
		m.mu.Unlock()
		return
	}
	if w.idleSince.IsZero() {
		w.idleSince = time.Now()
	}
	expired := time.Since(w.idleSince) >= m.idleTimeout
	m.mu.Unlock()
	if !expired {
		return
	}

	// Bind and release serialize per chat. A new prompt either resets the
	// clock before removal or binds a fresh worker after shutdown completes.
	finish, err := m.beginChange(context.Background(), id)
	if err != nil {
		return
	}
	defer finish()
	m.mu.Lock()
	if m.chats[id] != w || w.requests > 0 || w.idleSince.IsZero() {
		m.mu.Unlock()
		return
	}
	delete(m.chats, id)
	m.mu.Unlock()
	w.stop()
}
