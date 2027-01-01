package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
)

const (
	httpSchemeHTTP  = "http"
	httpSchemeHTTPS = "https"
)

const mcpSessionHeader = "Mcp-Session-Id"

// Session and stream state is protected by Host.mu. A session may reconnect,
// but has only one active notification stream. Different sessions are distinct
// clients even when they share the same session token.
type toolSession struct {
	stream       *toolStream
	initialTools []string
	invalidated  bool
}

type toolStream struct {
	wake chan struct{} // capacity one: notifications invalidate, not describe a delta
	done chan struct{}
}

// ServeSessionHTTP serves the session-scoped Streamable HTTP transport. Existing
// sessionless POST clients remain supported; initialize assigns a session ID
// for clients that listen for tools/list_changed notifications.
func (h *Host) ServeSessionHTTP(w http.ResponseWriter, r *http.Request, sessionID, token string) {
	permission, reason := h.access(r.Context(), sessionID, token, false)
	if reason != "" {
		log.Ctx(r.Context()).Warn().Str("session_ref", apperr.DiagnosticRef(sessionID)).Str("reason", reason).Msg("mcp http unauthorized")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Native MCP clients omit Origin. Browser requests must come from this
	// endpoint's origin rather than an unrelated site (DNS rebinding defense).
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != httpSchemeHTTP && u.Scheme != httpSchemeHTTPS) || !strings.EqualFold(u.Host, r.Host) || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			http.Error(w, "invalid Origin", http.StatusForbidden)
			return
		}
	}
	sid := r.Header.Get(mcpSessionHeader)
	if sid != "" && !h.hasToolSession(sessionID, sid) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusOK)
			return
		}
		// Session state is in-memory and lost on restart or another replica,
		// while the agent keeps sending its old ID (agents do not always
		// re-initialize on 404). The ID is not a credential — the bearer token
		// already authorized this session — so re-adopt it instead of failing.
		if !h.adoptToolSession(sessionID, sid) {
			http.Error(w, "MCP session not found", http.StatusNotFound)
			return
		}
		log.Ctx(r.Context()).Warn().Str("session_ref", apperr.DiagnosticRef(sessionID)).Msg("mcp http re-adopted unknown session")
	}
	switch r.Method {
	case http.MethodPost:
		h.servePost(w, r, sessionID, token)
	case http.MethodGet, http.MethodDelete:
		if sid == "" {
			http.Error(w, "Mcp-Session-Id required", http.StatusBadRequest)
			return
		}
		if r.Method == http.MethodDelete {
			h.deleteToolSession(sessionID, sid)
			w.WriteHeader(http.StatusOK)
			return
		}
		if !acceptsEventStream(r.Header.Get("Accept")) {
			http.Error(w, "Accept: text/event-stream required", http.StatusNotAcceptable)
			return
		}
		h.serveToolStream(w, r, sessionID, sid, func() bool {
			if !permission.platform {
				return true
			}
			_, reason := h.access(r.Context(), sessionID, token, false)
			return reason == ""
		})
	default:
		w.Header().Set("Allow", "POST, GET, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *Host) servePost(w http.ResponseWriter, r *http.Request, sessionID, token string) {
	body, err := readPost(r)
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var stream download
	if isRunner(r.Context()) && r.Header.Get("Accept") == "application/octet-stream" {
		stream.w = w
		r = r.WithContext(context.WithValue(r.Context(), downloadKey{}, &stream))
	}
	status, resp := h.dispatchPost(w.Header(), r, sessionID, token, body)
	if stream.started {
		return
	}
	if resp != nil {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if resp != nil {
		_, _ = w.Write(resp)
	}
}

type downloadKey struct{}
type download struct {
	w       http.ResponseWriter
	started bool
}

// A clean EOF and an exact byte count are both required. A late storage
// error cannot turn a partial response into a completed transfer.
func (d *download) send(r io.Reader, size int64) error {
	d.started = true
	d.w.Header().Set("Content-Type", "application/octet-stream")
	d.w.Header().Set("Trailer", "X-Grasp-Complete")
	d.w.WriteHeader(http.StatusOK)
	n, err := io.Copy(d.w, io.LimitReader(r, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return io.ErrUnexpectedEOF
	}
	d.w.Header().Set("X-Grasp-Complete", "1")
	return nil
}

type uploadKey struct{}
type upload struct {
	body io.Reader
	size int64
}

// The small JSON-RPC envelope travels separately from the raw file. Only the
// private listener can supply a stream. JSON clients cannot synthesize it.
func readPost(r *http.Request) ([]byte, error) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		return io.ReadAll(r.Body)
	}
	headers := r.Header.Values("X-Grasp-Artifact")
	if !isRunner(r.Context()) || len(headers) != 1 || len(headers[0]) > 8192 || r.ContentLength < 0 {
		return nil, ErrUnauthorized
	}
	meta, err := base64.RawURLEncoding.DecodeString(headers[0])
	if err != nil {
		return nil, err
	}
	*r = *r.WithContext(context.WithValue(r.Context(), uploadKey{}, upload{r.Body, r.ContentLength}))
	return meta, nil
}

func (h *Host) dispatchPost(header http.Header, r *http.Request, sessionID, token string, body []byte) (int, []byte) {
	release := h.acquireToolScope(sessionID)
	if release == nil {
		return http.StatusUnauthorized, nil
	}
	defer release()
	status, resp := h.serveRPC(r.Context(), sessionID, token, body)
	var req rpcRequest
	if json.Unmarshal(body, &req) == nil && req.Method == rpcMethodInitialize && status == http.StatusOK {
		header.Set(mcpSessionHeader, h.newToolSession(sessionID))
	}
	return status, resp
}

func acceptsEventStream(accept string) bool {
	for _, item := range strings.Split(accept, ",") {
		media, params, err := mime.ParseMediaType(strings.TrimSpace(item))
		if err == nil && media == "text/event-stream" {
			if q, ok := params["q"]; ok {
				quality, err := strconv.ParseFloat(q, 64)
				if err != nil || quality <= 0 || quality > 1 {
					continue
				}
			}
			return true
		}
	}
	return false
}

// Read persisted capabilities outside Host.mu. Different controllers can
// update the same session without touching this host's generation counter.
func (h *Host) toolGrants(sessionID string) []string {
	caps := h.ActiveCaps(sessionID)
	if caps == nil {
		return nil
	}
	names := slices.Clone(caps.Tools)
	slices.Sort(names)
	return slices.Compact(names)
}

func (h *Host) newToolSession(sessionID string) string {
	initial := h.toolGrants(sessionID)
	h.mu.Lock()
	defer h.mu.Unlock()
	id := uuid.NewString()
	if h.toolSessions[sessionID] == nil {
		h.toolSessions[sessionID] = map[string]*toolSession{}
	}
	h.toolSessions[sessionID][id] = &toolSession{initialTools: initial}
	return id
}

const maxToolSessionIDLen = 128

// adoptToolSession registers a client-supplied session ID for an authorized
// sessionID. IDs must be short visible ASCII per the Streamable HTTP spec. A
// session live under another session is never adopted.
func (h *Host) adoptToolSession(sessionID, sid string) bool {
	release := h.acquireToolScope(sessionID)
	if release == nil {
		return false
	}
	defer release()
	if len(sid) > maxToolSessionIDLen {
		return false
	}
	for _, c := range sid {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for other, sessions := range h.toolSessions {
		if other != sessionID && sessions[sid] != nil {
			return false
		}
	}
	if h.toolSessions[sessionID] == nil {
		h.toolSessions[sessionID] = map[string]*toolSession{}
	}
	if h.toolSessions[sessionID][sid] == nil {
		h.toolSessions[sessionID][sid] = &toolSession{invalidated: true}
	}
	return true
}

func (h *Host) hasToolSession(sessionID, sid string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.toolSessions[sessionID][sid] != nil
}

func (h *Host) deleteToolSession(sessionID, sid string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if session := h.toolSessions[sessionID][sid]; session != nil {
		if session.stream != nil {
			close(session.stream.done)
		}
		delete(h.toolSessions[sessionID], sid)
		if len(h.toolSessions[sessionID]) == 0 {
			delete(h.toolSessions, sessionID)
		}
	}
}

func (h *Host) closeToolSessionsLocked(sessionID string) {
	for _, session := range h.toolSessions[sessionID] {
		if session.stream != nil {
			close(session.stream.done)
		}
	}
	delete(h.toolSessions, sessionID)
}

// CloseToolStreams ends every open tool-list SSE stream but keeps the
// sessions, so http.Server.Shutdown is not held up by them. Clients reconnect
// and re-read the tool list.
func (h *Host) CloseToolStreams() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, sessions := range h.toolSessions {
		for _, session := range sessions {
			if session.stream != nil {
				close(session.stream.done)
				session.stream = nil
			}
		}
	}
}

// Start opens the lifetime for tool-stream keepalives.
func (h *Host) Start() { h.streamTickers.Start() }

// Stop releases stream timers after the HTTP shutdown hook drains tool streams.
func (h *Host) Stop() {
	h.streamTickers.Stop()
	h.closeToolScopes()
}

func (s *toolStream) notify() {
	select {
	case s.wake <- struct{}{}:
	default: // A queued invalidation already asks the client to read the latest list.
	}
}

func (h *Host) notifyToolSessionsLocked(sessionID string) {
	for _, session := range h.toolSessions[sessionID] {
		if session.stream != nil {
			session.stream.notify()
		}
	}
}

func (h *Host) serveToolStream(w http.ResponseWriter, r *http.Request, sessionID, sid string, authorized func() bool) {
	stream := &toolStream{wake: make(chan struct{}, 1), done: make(chan struct{})}
	h.mu.Lock()
	session := h.toolSessions[sessionID][sid]
	if session == nil {
		h.mu.Unlock()
		http.Error(w, "MCP session not found", http.StatusNotFound)
		return
	}
	if session.stream != nil {
		close(session.stream.done)
	}
	session.stream = stream
	// Re-send a prior invalidation on reconnect. A local session that
	// has never changed needs no synthetic notification.
	invalidate := session.invalidated || h.toolsListGen[sessionID] > 0
	initial := session.initialTools
	h.mu.Unlock()
	tools := h.toolGrants(sessionID)
	if invalidate || !slices.Equal(initial, tools) {
		stream.notify()
	}
	defer func() {
		h.mu.Lock()
		if session.stream == stream {
			session.stream = nil
		}
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	controller := http.NewResponseController(w)
	if controller.Flush() != nil {
		return
	}
	heartbeat := h.streamTickers.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	lastSent := -1
	for {
		heartbeatTick := false
		select {
		case <-r.Context().Done():
			return
		case <-stream.done:
			return
		case <-heartbeat.Done():
			return
		case <-stream.wake:
			// Local changes wake immediately. A heartbeat also checks the
			// authoritative session so missed peer updates converge.
		case <-heartbeat.C:
			heartbeatTick = true
		}
		if authorized != nil && !authorized() {
			return
		}
		gen := h.ToolsListGeneration(sessionID)
		current := h.toolGrants(sessionID)
		if heartbeatTick && slices.Equal(current, tools) {
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil || controller.Flush() != nil {
				return
			}
			continue
		}
		if gen == lastSent && slices.Equal(current, tools) {
			continue
		}
		h.mu.Lock()
		session.invalidated = true
		h.mu.Unlock()
		if _, err := fmt.Fprint(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n"); err != nil {
			return
		}
		if controller.Flush() != nil {
			return
		}
		lastSent, tools = gen, current
	}
}
