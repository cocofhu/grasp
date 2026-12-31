package projectchat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

const (
	generationHeader = "X-Grasp-Generation"
	maxBody          = 64 << 20
	// Only PUT bindings carry a full Agent snapshot. Allow Base64 expansion
	// of 64 MiB plus generated settings, environment and tool definitions.
	maxBindingBody = 96 << 20
)

var errBusy = errors.New("chat unavailable")

// Manager supervises per-chat processes; it never starts an Agent of its own.
// Binding changes serialize independently of turn, cancel and model requests.
type Manager struct {
	artifacts   artifactCache
	workspace   string
	homes       string
	secret      []byte
	boot        string
	executable  string
	idleTimeout time.Duration

	// Only shutdown takes the exclusive side. An individual binding
	// serializes on its own chat ID while other workers keep starting.
	lifetime sync.RWMutex
	closed   bool
	mu       sync.RWMutex
	changing map[string]chan struct{}
	chats    map[string]*worker
}

func New(workspace, password string) (*Manager, error) {
	if password == "" || !filepath.IsAbs(workspace) {
		return nil, errConfig
	}
	workspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	homes := filepath.Join(home, ".grasp", "chats")
	if inside(workspace, homes) {
		return nil, errConfig
	}
	return &Manager{
		workspace: workspace, homes: homes, executable: executable,
		idleTimeout: chatIdleTimeout(),
		boot:        rand.Text(), secret: []byte(password), chats: make(map[string]*worker),
		changing: make(map[string]chan struct{}),
	}, nil
}

func (m *Manager) lookup(id string) *worker {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.chats[id]
}

// beginChange admits one mutation per ID. Never wait for filesystem,
// worker or process I/O while holding the registry mutex.
func (m *Manager) beginChange(ctx context.Context, id string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m.lifetime.RLock()
		if m.closed {
			m.lifetime.RUnlock()
			return nil, errBusy
		}
		m.mu.Lock()
		wait := m.changing[id]
		if wait == nil {
			done := make(chan struct{})
			m.changing[id] = done
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				delete(m.changing, id)
				close(done)
				m.mu.Unlock()
				m.lifetime.RUnlock()
			}, nil
		}
		m.mu.Unlock()
		m.lifetime.RUnlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wait:
		}
	}
}

// beginChange serializes this chat while its old worker stops outside the lock.
func (m *Manager) remove(id string) {
	m.mu.Lock()
	old := m.chats[id]
	delete(m.chats, id)
	m.mu.Unlock()
	if old != nil {
		old.stop()
	}
}

func (m *Manager) bind(ctx context.Context, id string, body []byte) (*worker, error) {
	var spec launchConfig
	if json.Unmarshal(body, &spec) != nil {
		return nil, errConfig
	}
	root, err := spec.configRoot()
	if err != nil {
		return nil, err
	}
	dir, err := spec.openDirectory(m.workspace)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	digest := sha256.Sum256(body)
	if prev := m.lookup(id); prev != nil && !prev.exited() {
		if prev.digest == digest {
			m.mu.Lock()
			prev.idleSince = time.Time{}
			m.mu.Unlock()
			return prev, nil
		}
		// Don't kill an executing turn during recovery or configuration refresh.
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		busy, err := prev.activity(probe)
		cancel()
		if err != nil || busy {
			return nil, errBusy
		}
	}
	m.remove(id)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	home := filepath.Join(m.homes, id)
	w, err := m.start(id, home, root, spec, dir, digest)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.chats[id] = w
	m.mu.Unlock()
	go m.watchIdle(id, w)
	return w, nil
}

// requestBody authenticates platform calls separately from console cookies.
// The proof covers the full route, payload, chat and process generation.
func (m *Manager) requestBody(c *gin.Context, limit int64) ([]byte, bool) {
	r := c.Request
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, r.Body, limit))
	if err != nil {
		c.Status(http.StatusRequestEntityTooLarge)
		return nil, false
	}
	mac := hmac.New(sha256.New, m.secret)
	_, _ = fmt.Fprintf(mac, "grasp-chat-v1\n%s\n%s\n%s\n", r.Method, r.URL.RequestURI(), r.Header.Get(generationHeader))
	mac.Write(body)
	proof, err := hex.DecodeString(r.Header.Get("X-Grasp-Chat"))
	if err != nil || !hmac.Equal(proof, mac.Sum(nil)) {
		c.Status(http.StatusForbidden)
		return nil, false
	}
	return body, true
}

// Binding handles an authenticated PUT (ensure) or DELETE (release). A
// release retains native history for later continuation of this session.
func (m *Manager) Binding(c *gin.Context) {
	limit := int64(maxBody)
	if c.Request.Method == http.MethodPut {
		limit = maxBindingBody
	}
	body, ok := m.requestBody(c, limit)
	if !ok {
		return
	}
	id := c.Param("id")
	if !safeID.MatchString(id) || id == "default" {
		c.Status(http.StatusBadRequest)
		return
	}
	finish, err := m.beginChange(c.Request.Context(), id)
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	defer finish()
	if c.Request.Method == http.MethodDelete {
		m.remove(id)
		c.Status(http.StatusNoContent)
		return
	}
	w, err := m.bind(c.Request.Context(), id, body)
	switch {
	case errors.Is(err, errBusy):
		c.Status(http.StatusConflict)
	case errors.Is(err, errConfig):
		c.Status(http.StatusBadRequest)
	case err != nil:
		c.Status(http.StatusInternalServerError)
	default:
		c.Header(generationHeader, w.generation)
		c.Header(link.TurnReuseHeader, link.TurnReuseV1)
		c.Status(http.StatusNoContent)
	}
}

// Proxy accepts only the chat operations registered by the router. An
// unknown binding cannot fall back to any other session.
func (m *Manager) Proxy(c *gin.Context) {
	req := c.Request
	if req.URL.Path == "/ws" && req.URL.RawQuery == "probe=ready" {
		// The readiness probe must not provision a chat or launch a CLI.
		upgrader := websocket.Upgrader{}
		if conn, err := upgrader.Upgrade(c.Writer, req, nil); err == nil {
			_ = conn.Close()
		}
		return
	}
	body, ok := m.requestBody(c, maxBody)
	if !ok {
		return
	}
	id := c.Query("chat")
	w, release := m.acquire(id, req)
	if release != nil {
		defer release()
	}
	if req.URL.Path == link.TurnObservePath && (w == nil || w.exited() || w.generation != req.Header.Get(generationHeader)) {
		m.reportTurnLoss(c, id)
		return
	}
	if w == nil || w.exited() {
		c.Status(http.StatusNotFound)
		return
	}
	if gen := req.Header.Get(generationHeader); gen != "" && gen != w.generation {
		c.Status(http.StatusConflict)
		return
	}
	if len(body) > 0 {
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	if !w.platform.bind(req) {
		c.Status(http.StatusConflict)
		return
	}
	if reusableStart(req) {
		w.serveChannel(c.Writer, req, m.idleTimeout)
		return
	}
	w.serve(c.Writer, req)
}

// RuntimeActivity protects active workers, binding changes and background jobs.
func (m *Manager) RuntimeActivity() (bool, string) {
	m.mu.RLock()
	if len(m.changing) > 0 {
		m.mu.RUnlock()
		return true, "binding"
	}
	live := make([]*worker, 0, len(m.chats))
	for _, w := range m.chats {
		if !w.exited() {
			live = append(live, w)
		}
	}
	m.mu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, w := range live {
		busy, err := w.activity(ctx)
		if err != nil {
			return true, "unreachable"
		}
		if busy {
			return true, "chat"
		}
	}
	jobs, err := workspaceJobs(m.workspace, live)
	if err != nil {
		return true, "unreachable"
	}
	if jobs {
		return true, "background"
	}
	return false, ""
}

// Close shuts down native sessions before stopping the project runtime.
func (m *Manager) Close() {
	m.lifetime.Lock()
	defer m.lifetime.Unlock()
	m.closed = true
	m.mu.Lock()
	workers := m.chats
	m.chats = make(map[string]*worker)
	m.mu.Unlock()
	var group sync.WaitGroup
	for _, w := range workers {
		group.Go(w.stop)
	}
	group.Wait()
}

// A bind temporarily removes the old entry before waiting for its process.
// Only an unchanged, stable slot can prove absence. Never provision a Worker
// or pass an observation to the new occupant.
func (m *Manager) reportTurnLoss(c *gin.Context, id string) {
	req := c.Request
	original := req.Header.Get(generationHeader)
	if original == "" || !safeID.MatchString(id) || !link.IsTurnOperation(c.Query("operation")) {
		c.Status(http.StatusBadRequest)
		return
	}
	m.lifetime.RLock()
	m.mu.RLock()
	unstable := m.closed || m.changing[id] != nil
	var current string
	if w := m.chats[id]; w != nil && !w.exited() {
		current = w.generation
	}
	m.mu.RUnlock()
	m.lifetime.RUnlock()
	if unstable || current == original {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Header(link.TurnLossHeader, link.TurnLossProof(m.secret, req.URL.RequestURI(), original, m.boot, current))
	c.Status(http.StatusGone)
}
