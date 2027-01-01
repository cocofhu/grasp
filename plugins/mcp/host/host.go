// Package mcp implements the built-in grasp-tool MCP host.
//
// The Runner presents the active turn grant to the conversation endpoint.
// A shared project sandbox never identifies the caller of a tool.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// ErrUnauthorized is returned when a token does not match the session scope.
var ErrUnauthorized = errors.New("mcp: token not bound to session")

// Host resolves the authorization owner of each MCP request.
type Host struct {
	tools      *toolregistry.Registry
	mu         sync.RWMutex
	activeCaps map[string]*grantsapi.AgentCapabilities // sessionID -> tool grants
	// Local namespace owners take precedence over ordinary conversations.
	scopes     []ScopeSource
	toolScopes []toolScope
	// When configured, session grants are refreshed from storage on every call.
	platform      PlatformSource
	activeSrc     SessionSource
	toolsListGen  map[string]int
	toolSessions  map[string]map[string]*toolSession // sessionID -> MCP session ID -> subscription
	streamTickers lifecycle.Tickers
	// auditHook records structured, redacted MCP tool calls into the workspace audit log.
	// Nil ⇒ no audit.
	auditHook AuditHook
}

// AuditHook records an MCP tool invocation (already
// intended for redaction by the implementation).
type AuditHook func(sessionID, tool string, args map[string]any, resultText string, isError bool)

// ScopeSource is one namespace owner's authorization rule. owned reports
// whether sessionID belongs to this owner; when it does, token is the bound token
// and live whether the owner still grants access. Every call reads the
// owner's current state, so a token ends with its owner without anyone
// revoking it.
type ScopeSource func(sessionID string) (token string, live, owned bool)

// SessionSource resolves current session grants from storage.
type SessionSource func(sessionID string) (*grantsapi.AgentCapabilities, bool)

// NewTransport creates the session transport before project providers exist.
// The installation binds its catalog once, before dispatching any requests.
func NewTransport() *Host {
	return &Host{
		activeCaps:   map[string]*grantsapi.AgentCapabilities{},
		toolsListGen: map[string]int{},
		toolSessions: map[string]map[string]*toolSession{},
	}
}

// AddScopeSource registers a namespace owner's authorization rule. Call
// during wiring, before the host serves requests.
func (h *Host) AddScopeSource(src ScopeSource) {
	h.mu.Lock()
	h.scopes = append(h.scopes, src)
	h.mu.Unlock()
}

// ToolScope owns a restricted namespace for one installation. An ended
// session stays owned so no ordinary resolver can revive it.
type ToolScope interface {
	ResolveScope(sessionID string) (token string, live, owned bool)
	// AcquireScope pins a live session until release. A nil release
	// for an owned namespace means that revocation has already started.
	AcquireScope(sessionID string) (release func(), owned bool)
	Close()
}

type toolScope struct {
	name  string
	owner ToolScope
	tools []string
}

// InstallToolScope reuses the namespace owner on repeated HTTP mounts.
// Only a newly installed owner is retained and closed by the host.
func (h *Host) InstallToolScope(name string, owner ToolScope, tools []string) ToolScope {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, scope := range h.toolScopes {
		if scope.name == name {
			return scope.owner
		}
	}
	h.toolScopes = append(h.toolScopes, toolScope{name: name, owner: owner, tools: slices.Clone(tools)})
	return owner
}

// Do not pin a session while waiting for client input or streaming events.
func (h *Host) acquireToolScope(sessionID string) func() {
	h.mu.RLock()
	scopes := h.toolScopes
	h.mu.RUnlock()
	for _, scope := range scopes {
		if release, owned := scope.owner.AcquireScope(sessionID); owned {
			return release
		}
	}
	return func() {}
}

func (h *Host) closeToolScopes() {
	h.mu.RLock()
	scopes := h.toolScopes
	h.mu.RUnlock()
	// Close can release sessions and re-enter the host.
	for _, scope := range scopes {
		scope.owner.Close()
	}
}

// SetSessionSource makes persisted session grants authoritative on every call.
func (h *Host) SetSessionSource(src SessionSource) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if src == nil {
		return errors.New("missing MCP session source")
	}
	if h.activeSrc != nil {
		return errors.New("MCP session source already installed")
	}
	h.activeSrc = src
	return nil
}

// SetAuditHook wires MCP audit recording.
func (h *Host) SetAuditHook(fn AuditHook) {
	h.mu.Lock()
	h.auditHook = fn
	h.mu.Unlock()
}

// SetActiveSession updates grants and signals tool list changes.
func (h *Host) SetActiveSession(sessionID string, caps *grantsapi.AgentCapabilities) {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.activeCaps[sessionID]
	changed := (previous == nil) != (caps == nil) || (caps != nil && previous != nil && !slices.Equal(previous.Tools, caps.Tools))
	if changed {
		h.toolsListGen[sessionID]++
		h.notifyToolSessionsLocked(sessionID)
	}
	h.activeCaps[sessionID] = caps
}

// ActiveCaps returns the capabilities of the current session,
// or nil when unknown (nil grants nothing).
func (h *Host) ActiveCaps(sessionID string) *grantsapi.AgentCapabilities {
	h.mu.RLock()
	caps, src, scoped := h.activeCaps[sessionID], h.activeSrc, h.toolScopes
	h.mu.RUnlock()
	for _, scope := range scoped {
		if _, live, owned := scope.owner.ResolveScope(sessionID); owned {
			if !live {
				return nil
			}
			return &grantsapi.AgentCapabilities{Tools: slices.Clone(scope.tools)}
		}
	}
	if src == nil {
		return caps
	}
	grants, ok := src(sessionID)
	if !ok {
		return nil
	}
	return grants
}

// Denial reasons reported by checkScope (also used as log values).
const (
	scopeUnknown  = "unknown_scope"
	scopeEnded    = "scope_ended"
	tokenMismatch = "token_mismatch"
)

// checkScope asks the namespace owner whether token may act on sessionID.
// It returns "" when authorized, otherwise the denial reason.
func (h *Host) checkScope(sessionID, token string) string {
	_, reason := h.access(context.Background(), sessionID, token, false)
	return reason
}

type resolvedScope struct {
	token                   string
	live, owned, restricted bool
}

func (s resolvedScope) check(token string) string {
	want, live, owned := s.token, s.live, s.owned
	if !owned {
		return scopeUnknown
	}
	if !live {
		return scopeEnded
	}
	if want == "" || token == "" || subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
		return tokenMismatch
	}
	return ""
}

func (h *Host) resolveScope(sessionID string) resolvedScope {
	h.mu.RLock()
	scoped, scopes := h.toolScopes, h.scopes
	h.mu.RUnlock()
	for _, scope := range scoped {
		if token, live, owned := scope.owner.ResolveScope(sessionID); owned {
			return resolvedScope{token: token, live: live, owned: true, restricted: true}
		}
	}
	for _, src := range scopes {
		if token, live, owned := src(sessionID); owned {
			return resolvedScope{token: token, live: live, owned: true}
		}
	}
	return resolvedScope{}
}

func (h *Host) scopeLive(sessionID string) bool {
	s := h.resolveScope(sessionID)
	if s.owned {
		return s.live
	}
	h.mu.RLock()
	src := h.activeSrc
	h.mu.RUnlock()
	if src == nil {
		return false
	}
	_, ok := src(sessionID)
	return ok
}

// authorize verifies token is bound to sessionID and its owner is still live.
func (h *Host) authorize(sessionID, token string) bool {
	return h.checkScope(sessionID, token) == ""
}

// RequireSession checks the live bearer again when a tool accesses session data.
// The chat can restart while the host refreshes the Agent's grants.
func (h *Host) RequireSession(sessionID, token string) error {
	if !h.authorize(sessionID, token) {
		return ErrUnauthorized
	}
	return nil
}

// ReleaseSession frees tool connections and grants only after
// the session's persisted scope has ended.
func (h *Host) ReleaseSession(sessionID, reason string) {
	if h.scopeLive(sessionID) {
		log.Warn().Str("session_ref", apperr.DiagnosticRef(sessionID)).Str("reason", reason).Msg("mcp release refused: scope still live")
		return
	}
	h.mu.Lock()
	delete(h.activeCaps, sessionID)
	h.closeToolSessionsLocked(sessionID)
	delete(h.toolsListGen, sessionID)
	h.mu.Unlock()
	log.Info().Str("session_ref", apperr.DiagnosticRef(sessionID)).Str("reason", reason).Msg("mcp session released")
}

// NewToken mints a random secret for a dedicated, non-conversation namespace. crypto/rand failing is
// catastrophic and must never yield a weak/predictable (all-zero) token that
// would let any sandbox forge another session's identity — so we panic rather than
// silently degrade authorization.
func NewToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("mcp: crypto/rand unavailable, cannot mint session token: %v", err))
	}
	return hex.EncodeToString(b)
}
