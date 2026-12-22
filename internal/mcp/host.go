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

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
	previewexposeapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/shutdown"
)

// ErrUnauthorized is returned when a token does not match the session scope.
var ErrUnauthorized = errors.New("mcp: token not bound to session")

// ArtifactInfo is the listing entry returned by list_artifacts.
type ArtifactInfo = artifactapi.Info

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
	workspaceTool WorkspaceTool
	tools         *toolapi.Registry
	mu            sync.RWMutex
	activeCaps    map[string]*models.AgentCapabilities // sessionID -> tool grants
	activeLang    map[string]lang.Tag                  // sessionID -> session language
	store         Store
	artifactFiles ArtifactFiles
	// The worker drains each session’s structured prompts at turn completion.
	pending      map[string][]models.ReactQuestion
	pendingForms map[string][]models.ReactForm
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
	streamTickers shutdown.Tickers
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

// SessionSource resolves current session grants and language from storage.
type SessionSource func(sessionID string) (*models.AgentCapabilities, lang.Tag, bool)

// NewHost builds a host backed by the given store.
func NewHost(store Store) *Host {
	host := &Host{
		activeCaps:   map[string]*models.AgentCapabilities{},
		activeLang:   map[string]lang.Tag{},
		pending:      map[string][]models.ReactQuestion{},
		pendingForms: map[string][]models.ReactForm{},
		previewMem:   map[string]PreviewPort{},
		toolsListGen: map[string]int{},
		toolSessions: map[string]map[string]*toolSession{},
		store:        store,
	}
	host.tools = newToolRegistry(host)
	return host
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

// SetActiveSession updates grants and language and signals tool list changes.
func (h *Host) SetActiveSession(sessionID string, caps *models.AgentCapabilities, l lang.Tag) {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.activeCaps[sessionID]
	changed := (previous == nil) != (caps == nil) || (caps != nil && previous != nil && !slices.Equal(previous.Tools, caps.Tools))
	if changed || h.activeLang[sessionID] != l {
		h.toolsListGen[sessionID]++
		h.notifyToolSessionsLocked(sessionID)
	}
	h.activeCaps[sessionID] = caps
	h.activeLang[sessionID] = l
}

// ActiveCaps returns the capabilities of the current session,
// or nil when unknown (nil grants nothing).
func (h *Host) ActiveCaps(sessionID string) *models.AgentCapabilities {
	caps, _ := h.activeBinding(sessionID)
	return caps
}

// ActiveLanguage returns the current session's language, or the default when unset.
func (h *Host) ActiveLanguage(sessionID string) lang.Tag {
	_, l := h.activeBinding(sessionID)
	return lang.OrDefault(l)
}

// Use current grants on every tool invocation, including after revocation.
func (h *Host) activeBinding(id string) (*models.AgentCapabilities, lang.Tag) {
	h.mu.RLock()
	caps, l, src := h.activeCaps[id], h.activeLang[id], h.activeSrc
	h.mu.RUnlock()
	if src == nil {
		return caps, l
	}
	grants, language, ok := src(id)
	if !ok {
		return nil, lang.Default
	}
	return grants, language
}

// SetPendingQuestions records the structured questions the agent raised this
// turn for this session.
func (h *Host) SetPendingQuestions(sessionID string, qs []models.ReactQuestion) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending[sessionID] = qs
}

// TakePendingQuestions returns and clears the pending questions for
// (sessionID). Reading is destructive so a subsequent turn starts clean.
func (h *Host) TakePendingQuestions(sessionID string) []models.ReactQuestion {
	h.mu.Lock()
	defer h.mu.Unlock()
	qs := h.pending[sessionID]
	delete(h.pending, sessionID)
	return qs
}

// SetPendingForms records plaintext forms the agent raised this turn via
// ask_form for this session.
func (h *Host) SetPendingForms(sessionID string, forms []models.ReactForm) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pendingForms[sessionID] = forms
}

// TakePendingForms returns and clears pending forms for (sessionID).
func (h *Host) TakePendingForms(sessionID string) []models.ReactForm {
	h.mu.Lock()
	defer h.mu.Unlock()
	forms := h.pendingForms[sessionID]
	delete(h.pendingForms, sessionID)
	return forms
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

// ReleaseSession frees tool connections, grants and pending prompts only after
// the session's persisted scope has ended.
func (h *Host) ReleaseSession(sessionID, reason string) {
	if h.scopeLive(sessionID) {
		log.Warn().Str("session_id", sessionID).Str("reason", reason).Msg("mcp release refused: scope still live")
		return
	}
	h.mu.Lock()
	delete(h.previewMem, sessionID)
	delete(h.activeCaps, sessionID)
	delete(h.activeLang, sessionID)
	delete(h.pending, sessionID)
	delete(h.pendingForms, sessionID)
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
		return "", artifactapi.ErrNotFound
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
		return "", artifactapi.ErrNotFound
	}
	name = strings.TrimSpace(name)
	content = strings.TrimSpace(content)
	if err := ValidateImageArtifactUpload(name); err != nil {
		return "", err
	}
	if content == "" {
		return "", prompts.NewError(prompts.McpImageUploadEmpty, nil)
	}
	raw, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return "", prompts.NewError(prompts.McpImageUploadNotBase64, nil)
	}
	if mime := http.DetectContentType(raw); !strings.HasPrefix(mime, "image/") {
		return "", prompts.NewError(prompts.McpImageUploadNotImage, prompts.Args{"MIME": mime})
	}
	return h.store.Save(sessionID, name, "image", content)
}

// ReadArtifact returns a previously-written artifact within the same session.
func (h *Host) ReadArtifact(sessionID, token, name string) (string, error) {
	if !h.authorize(sessionID, token) {
		return "", ErrUnauthorized
	}
	if h.store == nil {
		return "", artifactapi.ErrNotFound
	}
	if records, ok := h.store.(interface {
		LookupArtifact(string, string) (artifactapi.Artifact, bool)
	}); ok {
		a, found := records.LookupArtifact(sessionID, name)
		kind := models.ArtifactKind(a.Kind)
		if found && (kind == models.ArtifactKindImage || kind == models.ArtifactKindVideo || kind == models.ArtifactKindAudio || kind == models.ArtifactKindPDF || kind == models.ArtifactKindFile) {
			encoded, err := json.Marshal(artifactapi.Attachment{ArtifactID: a.ID, Revision: a.Revision, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes})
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
		return nil, artifactapi.ErrNotFound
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
