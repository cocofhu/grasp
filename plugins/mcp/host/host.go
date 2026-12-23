// Package mcp implements the built-in grasp-tool MCP host.
//
// Each conversation has its own endpoint, grants and revocable token.
// A shared project sandbox never identifies the caller of a tool.
package mcp

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
	previewexposeapi "github.com/cocofhu/grasp/plugins/preview-expose/api"
)

// ErrUnauthorized is returned when a token does not match the session scope.
var ErrUnauthorized = errors.New("mcp: token not bound to session")

// ArtifactInfo is the listing entry returned by list_artifacts.
type ArtifactInfo = attachments.Info

// Store is the persistence backend for MCP artifacts.
type Store interface {
	Save(sessionID, name, kind, content string) (id string, err error)
	Get(sessionID, name string) (content string, ok bool)
	List(sessionID string) []ArtifactInfo
}

type ArtifactDeleter interface {
	Delete(sessionID, name string) error
}

// Host manages per-session scoped endpoints and tokens.
type Host struct {
	StoreInteraction func(string, []message.ReactQuestion, []message.ReactForm) error
	workspaceTool    WorkspaceTool
	tools            *toolregistry.Registry
	mu               sync.RWMutex
	activeCaps       map[string]*grantsapi.AgentCapabilities // sessionID -> tool grants
	store            Store
	artifactFiles    ArtifactFiles
	// conversationHistory reads the current conversation from its original
	// message store. The session token supplies scope; callers never choose a thread.
	conversationHistory ConversationHistoryProvider
	// scopes are consulted in order by authorize; the first that owns a sessionID
	// decides. No scope source ⇒ every token is rejected.
	scopes []ScopeSource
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
type ArtifactPreviewFunc func(sessionID, name string) error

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

// NewHost builds a host backed by the given store.
func NewHost(store Store) *Host {
	host := NewTransport()
	host.store = store
	host.tools = newToolRegistry(host, ToolInputs{})
	return host
}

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

// SetSessionSource makes persisted session grants authoritative on every call.
func (h *Host) SetSessionSource(src SessionSource) {
	h.mu.Lock()
	h.activeSrc = src
	h.mu.Unlock()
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
	caps, src := h.activeCaps[sessionID], h.activeSrc
	h.mu.RUnlock()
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
	h.mu.RLock()
	scopes := h.scopes
	h.mu.RUnlock()
	for _, src := range scopes {
		want, live, owned := src(sessionID)
		if !owned {
			continue
		}
		if !live {
			return scopeEnded
		}
		if want == "" || token == "" || subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
			return tokenMismatch
		}
		return ""
	}
	return scopeUnknown
}

// scopeLive reports whether sessionID's owner still grants access.
func (h *Host) scopeLive(sessionID string) bool {
	h.mu.RLock()
	scopes := h.scopes
	h.mu.RUnlock()
	for _, src := range scopes {
		if _, live, owned := src(sessionID); owned {
			return live
		}
	}
	return false
}

// authorize verifies token is bound to sessionID and its owner is still live.
func (h *Host) authorize(sessionID, token string) bool {
	return h.checkScope(sessionID, token) == ""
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
func (h *Host) BindArtifactStore(store Store) {
	if h.store != nil || store == nil {
		panic("invalid artifact binding")
	}
	h.store = store
}

// WriteArtifact writes to the authenticated session. A missing kind is
// inferred from the extension. Image uploads use upload_image_artifact.
func (h *Host) WriteArtifact(sessionID, token, name, content, kind string) (string, error) {
	if !h.authorize(sessionID, token) {
		return "", ErrUnauthorized
	}
	if h.store == nil {
		return "", attachments.ErrNotFound
	}
	resolved, err := ResolveWriteArtifactKind(name, kind)
	if err != nil {
		return "", err
	}
	kind = resolved
	return h.store.Save(sessionID, name, kind, content)
}

// UploadImageArtifact persists a base64-encoded image under the session namespace.
// It bypasses write_artifact's kind=image rejection and is intended for the
// sandbox artifact-upload CLI (tools/call upload_image_artifact), not agents.
func (h *Host) UploadImageArtifact(sessionID, token, name, content string) (string, error) {
	if !h.authorize(sessionID, token) {
		return "", ErrUnauthorized
	}
	if h.store == nil {
		return "", attachments.ErrNotFound
	}
	name = strings.TrimSpace(name)
	content = strings.TrimSpace(content)
	if err := ValidateImageArtifactUpload(name); err != nil {
		return "", err
	}
	if content == "" {
		return "", i18n.NewError(mcpmsg.McpImageUploadEmpty, nil)
	}
	raw, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return "", i18n.NewError(mcpmsg.McpImageUploadNotBase64, nil)
	}
	if mime := http.DetectContentType(raw); !strings.HasPrefix(mime, "image/") {
		return "", i18n.NewError(mcpmsg.McpImageUploadNotImage, i18n.Args{"MIME": mime})
	}
	return h.store.Save(sessionID, name, "image", content)
}

// ReadArtifact returns a previously-written artifact within the same session.
func (h *Host) ReadArtifact(sessionID, token, name string) (string, error) {
	if !h.authorize(sessionID, token) {
		return "", ErrUnauthorized
	}
	if h.store == nil {
		return "", attachments.ErrNotFound
	}
	if records, ok := h.store.(interface {
		LookupArtifact(string, string) (attachments.Artifact, bool)
	}); ok {
		a, found := records.LookupArtifact(sessionID, name)
		kind := attachments.ArtifactKind(a.Kind)
		if found && (kind == attachments.ArtifactKindImage || kind == attachments.ArtifactKindVideo || kind == attachments.ArtifactKindAudio || kind == attachments.ArtifactKindPDF || kind == attachments.ArtifactKindFile) {
			encoded, err := json.Marshal(attachments.Attachment{ArtifactID: a.ID, Revision: a.Revision, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes})
			return string(encoded), err
		}
	}
	content, ok := h.store.Get(sessionID, name)
	if !ok {
		return "", errors.New("mcp: artifact not found")
	}
	return content, nil
}

// ListArtifacts returns the products of the authorized session.
func (h *Host) ListArtifacts(sessionID, token string) ([]ArtifactInfo, error) {
	if !h.authorize(sessionID, token) {
		return nil, ErrUnauthorized
	}
	if h.store == nil {
		return nil, attachments.ErrNotFound
	}
	return h.store.List(sessionID), nil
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
