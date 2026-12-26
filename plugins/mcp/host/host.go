// Package mcp implements the built-in grasp-tool MCP host.
//
// Each conversation has its own endpoint, grants and revocable token.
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

	"github.com/cocofhu/grasp/kernel/lifecycle"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	previewexposeapi "github.com/cocofhu/grasp/plugins/preview-expose/api"
)

// ErrUnauthorized is returned when a token does not match the session scope.
var ErrUnauthorized = errors.New("mcp: token not bound to session")

// Host manages per-session scoped endpoints and tokens.
type Host struct {
	StoreInteraction func(context.Context, string, []message.ReactQuestion, []message.ReactForm) error
	workspaceTool    WorkspaceTool
	tools            *toolregistry.Registry
	mu               sync.RWMutex
	activeCaps       map[string]*grantsapi.AgentCapabilities // sessionID -> tool grants
	store            toolregistry.ArtifactStore
	artifactFiles    toolregistry.ArtifactFiles
	artifactTurn     toolregistry.ArtifactTurn
	referenceReader  ReferenceReader
	// scopes are consulted in order by authorize; the first that owns a sessionID
	// decides. No scope source ⇒ every token is rejected.
	scopes     []ScopeSource
	toolScopes []toolScope
	// When configured, session grants are refreshed from storage on every call.
	activeSrc SessionSource
	// Local registrations are used only when there is no shared store.
	previewMem    map[string]PreviewPort
	previewExpose previewexposeapi.Selector
	previewStore  PreviewStore
	previewOps    PreviewSandboxOps
	// previewLocks serializes preview replacement per session and sandbox.
	previewLocks  map[string]*previewLock
	toolsListGen  map[string]int
	toolSessions  map[string]map[string]*toolSession // sessionID -> MCP session ID -> subscription
	streamTickers lifecycle.Tickers
	// artifactPreview pins an artifact to its conversation.
	artifactPreview ArtifactPreviewFunc
	// auditHook records structured, redacted MCP tool calls into the workspace audit log.
	// Nil ⇒ no audit.
	auditHook AuditHook
}

// ArtifactPreviewFunc pins an existing artifact name to a conversation.
type ArtifactPreviewFunc func(ctx context.Context, sessionID, name string) error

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
		previewMem:   map[string]PreviewPort{},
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

// SetArtifactPreviewHook wires persistence + WS notify for set_artifact_preview.
func (h *Host) SetArtifactPreviewHook(fn ArtifactPreviewFunc) {
	h.mu.Lock()
	h.artifactPreview = fn
	h.mu.Unlock()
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

// checkScope asks the owning ScopeSource whether token may act on sessionID.
// It returns "" when authorized, otherwise the denial reason.
func (h *Host) checkScope(sessionID, token string) string {
	scope := h.resolveScope(sessionID)
	return scope.check(token)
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
	return s.owned && s.live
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
		log.Warn().Str("session_id", sessionID).Str("reason", reason).Msg("mcp release refused: scope still live")
		return
	}
	h.mu.Lock()
	delete(h.previewMem, sessionID)
	delete(h.activeCaps, sessionID)
	h.closeToolSessionsLocked(sessionID)
	delete(h.toolsListGen, sessionID)
	h.mu.Unlock()
	log.Info().Str("session_id", sessionID).Str("reason", reason).Msg("mcp session released")
}

// BindArtifactStore runs during assembly before the first session is served.
func (h *Host) BindArtifactStore(store toolregistry.ArtifactStore) {
	if h.store != nil || store == nil {
		panic("invalid artifact binding")
	}
	h.store = store
}

// NewToken mints a per-session MCP bearer token. crypto/rand failing is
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
