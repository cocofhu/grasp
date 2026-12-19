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

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
	previewapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/shutdown"
	"github.com/rs/zerolog/log"
)

// ErrUnauthorized is returned when a token does not match the run scope.
var ErrUnauthorized = errors.New("mcp: token not bound to run")

// ArtifactInfo is the listing entry returned by list_artifacts.
type ArtifactInfo = artifactapi.Info

// ArtifactStamp is the live revision of one run artifact. The product store
// keeps a single row per name, so a later execution tells its own write from
// an earlier visit by comparing this revision with the baseline it recorded
// on entry.
type ArtifactStamp = artifactapi.Stamp

// StampStore is an optional Store capability. When present, a node visit can
// require a conclusion to be rewritten instead of reusing the previous
// execution's same-named file.
type StampStore interface {
	Stamps(runID string) []ArtifactStamp
}

// Historical feedback-ledger file names. Lists, search, and reads treat these
// as absent. The names stay recognizable so leftover rows are not shown.
const (
	FeedbackIndexArtifactName = artifactapi.FeedbackIndexArtifactName
	FeedbackArtifactPrefix    = artifactapi.FeedbackArtifactPrefix
)

// IsFeedbackArtifactName reports whether name is a historical feedback-ledger file.
func IsFeedbackArtifactName(name string) bool {
	return artifactapi.IsFeedbackArtifactName(name)
}

// Store is the persistence backend for MCP artifacts.
type Store interface {
	Save(runID, nodeID, name, kind, content string) (id string, err error)
	Get(runID, name string) (content string, ok bool)
	List(runID string) []ArtifactInfo
}

type ArtifactDeleter interface {
	Delete(runID, name string) error
}

// Host manages per-run scoped endpoints and tokens.
type Host struct {
	workspaceTool WorkspaceTool
	tools         *toolapi.Registry
	mu            sync.RWMutex
	active        map[string]string                    // runID -> currently-executing nodeID
	activeCaps    map[string]*models.AgentCapabilities // runID -> active node's Agent capabilities
	activeLang    map[string]lang.Tag                  // runID -> active node's frozen language
	store         Store
	artifactFiles ArtifactFiles
	// pending holds structured questions raised via the ask_question tool,
	// keyed runID -> nodeID. The engine drains them (TakePendingQuestions)
	// right after the react turn returns and persists them on the agent
	// message; they never outlive the turn that produced them.
	pending map[string]map[string][]models.ReactQuestion
	// pendingForms holds ask_form payloads for preflight (mirror of pending).
	pendingForms map[string]map[string][]models.ReactForm
	// calls buffers the built-in MCP tool invocations made during a node's
	// execution, keyed runID -> nodeID. The engine drains them (TakeMcpCalls)
	// in saveState so each StateRun row carries its own tool-call trace.
	calls map[string]map[string][]models.McpCall
	// conversationHistory reads the current Solo conversation from its original
	// message store. The run token supplies scope; callers never choose a thread.
	conversationHistory ConversationHistoryProvider
	// scopes are consulted in order by authorize; the first that owns a runID
	// decides. No scope source ⇒ every token is rejected.
	scopes []ScopeSource
	// activeSrc is the persistence-backed fallback for the active node:
	// given a runID it resolves the run's current node id, capabilities and language from
	// the DB. When the in-memory SetActiveNode registration is missing —
	// server restarted mid-run, or the MCP call is served by a replica that
	// never executed the node (e.g. a review sandbox kept alive during
	// waiting_human) — the gate would otherwise see no capabilities and
	// wrongly reject set_preview / set_*.
	// Nil ⇒ no fallback. See ActiveCaps.
	activeSrc ActiveNodeSource
	// The active preview registration for each run/node, keyed runID|nodeID.
	previewMem            map[string]PreviewPort
	previewBase           string
	previewProxyHardening bool
	previewExpose         previewapi.Selector
	previewStore          PreviewStore
	previewOps            PreviewSandboxOps
	// previewLocks serializes preview replacement per node and sandbox. Switching
	// the injector and writing the single active registration must not interleave.
	previewLocks  map[string]*sync.Mutex
	toolsListGen  map[string]int
	toolSessions  map[string]map[string]*toolSession // runID -> MCP session ID -> subscription
	streamTickers shutdown.Tickers
	// afterWrite is an optional hook invoked after a successful store.Save from
	// WriteArtifact (e.g. engine syncs mapped primary outputs + pending BodyMd).
	// Nil ⇒ no-op. Must not call back into WriteArtifact.
	afterWrite AfterWriteFunc
	// artifactPreview pins an artifact to its conversation.
	artifactPreview ArtifactPreviewFunc
	// auditHook records structured, redacted MCP tool calls into the workspace audit log.
	// Nil ⇒ no audit (debug McpCalls still recorded separately).
	auditHook AuditHook
}

// AfterWriteFunc is called after WriteArtifact successfully persists content.
// runID/nodeID/name/content/kind mirror the Save arguments.
type AfterWriteFunc func(runID, nodeID, name, content, kind string)

// ArtifactPreviewFunc pins an existing artifact name onto a react conversation.
type ArtifactPreviewFunc func(runID, nodeID, name string) error

// AuditHook records an MCP tool invocation (already
// intended for redaction by the implementation). nodeID is ActiveNode at call time.
type AuditHook func(runID, nodeID, tool string, args map[string]any, resultText string, isError bool)

// ScopeSource is one namespace owner's authorization rule. owned reports
// whether runID belongs to this owner; when it does, token is the bound token
// and live whether the owner still grants access. Every call reads the
// owner's current state, so a token ends with its owner without anyone
// revoking it.
type ScopeSource func(runID string) (token string, live, owned bool)

// ActiveNodeSource resolves a run's current node ID, capabilities and language from
// persistence. ok is false when the run has no resolvable active node.
type ActiveNodeSource func(runID string) (nodeID string, caps *models.AgentCapabilities, l lang.Tag, ok bool)

// NewHost builds a host backed by the given store.
func NewHost(store Store) *Host {
	host := &Host{
		active:       map[string]string{},
		activeCaps:   map[string]*models.AgentCapabilities{},
		activeLang:   map[string]lang.Tag{},
		pending:      map[string]map[string][]models.ReactQuestion{},
		pendingForms: map[string]map[string][]models.ReactForm{},
		calls:        map[string]map[string][]models.McpCall{},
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

// SetActiveNodeSource wires the persistence-backed fallback for the active node.
func (h *Host) SetActiveNodeSource(src ActiveNodeSource) {
	h.mu.Lock()
	h.activeSrc = src
	h.mu.Unlock()
}

// SetAfterWriteArtifact wires a post-Save hook for WriteArtifact (engine sync).
func (h *Host) SetAfterWriteArtifact(fn AfterWriteFunc) {
	h.mu.Lock()
	h.afterWrite = fn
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

// recordMcpCall appends a tool-call trace entry for (runID, nodeID).
func (h *Host) recordMcpCall(runID, nodeID string, call models.McpCall) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.calls[runID] == nil {
		h.calls[runID] = map[string][]models.McpCall{}
	}
	h.calls[runID][nodeID] = append(h.calls[runID][nodeID], call)
}

// SnapshotMcpCalls returns a stable prefix for a visit and an acknowledgement
// to run only after its database transaction commits. Later calls stay buffered.
func (h *Host) SnapshotMcpCalls(runID, nodeID string) ([]models.McpCall, func()) {
	if h == nil {
		return nil, nil
	}
	calls := h.PeekMcpCalls(runID, nodeID)
	if len(calls) == 0 {
		return nil, nil
	}
	return calls, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		current := h.calls[runID][nodeID]
		if len(current) < len(calls) || !slices.Equal(current[:len(calls)], calls) {
			return
		}
		if len(current) == len(calls) {
			delete(h.calls[runID], nodeID)
		} else {
			h.calls[runID][nodeID] = slices.Clone(current[len(calls):])
		}
	}
}

// TakeMcpCalls returns and clears the buffered tool-call trace for
// (runID, nodeID); draining is destructive so each execution gets its own set.
func (h *Host) TakeMcpCalls(runID, nodeID string) []models.McpCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	byNode := h.calls[runID]
	if byNode == nil {
		return nil
	}
	cs := byNode[nodeID]
	delete(byNode, nodeID)
	return cs
}

// PeekMcpCalls returns the buffered tool-call trace for (runID, nodeID) without
// clearing when a conversation ends.
func (h *Host) PeekMcpCalls(runID, nodeID string) []models.McpCall {
	h.mu.RLock()
	defer h.mu.RUnlock()
	byNode := h.calls[runID]
	if byNode == nil {
		return nil
	}
	cs := byNode[nodeID]
	if len(cs) == 0 {
		return nil
	}
	out := make([]models.McpCall, len(cs))
	copy(out, cs)
	return out
}

// SetActiveNode records the local binding for a conversation.
func (h *Host) SetActiveNode(runID, nodeID string, caps *models.AgentCapabilities, l lang.Tag) {
	h.mu.Lock()
	h.setActiveNodeLocked(runID, nodeID, caps, l)
	h.mu.Unlock()
}

func (h *Host) setActiveNodeLocked(runID, nodeID string, caps *models.AgentCapabilities, l lang.Tag) {
	previous := h.activeCaps[runID]
	changed := (previous == nil) != (caps == nil) || (caps != nil && previous != nil && !slices.Equal(previous.Tools, caps.Tools))
	if changed || h.activeLang[runID] != l {
		h.toolsListGen[runID]++
		h.notifyToolSessionsLocked(runID)
	}
	h.active[runID] = nodeID
	h.activeCaps[runID] = caps
	h.activeLang[runID] = l
}

// ActiveNode returns the run's currently-executing node, or "mcp" if unknown.
func (h *Host) ActiveNode(runID string) string {
	nodeID, _, _ := h.activeBinding(runID)
	if nodeID == "" {
		return "mcp"
	}
	return nodeID
}

// ActiveCaps returns the capabilities of the run's currently-executing node,
// or nil when unknown (nil grants nothing).
func (h *Host) ActiveCaps(runID string) *models.AgentCapabilities {
	_, caps, _ := h.activeBinding(runID)
	return caps
}

// ActiveLanguage returns the current node's frozen language, or the default when unset.
func (h *Host) ActiveLanguage(runID string) lang.Tag {
	_, _, l := h.activeBinding(runID)
	return lang.OrDefault(l)
}

// Use current grants on every tool invocation, including after revocation.
func (h *Host) activeBinding(id string) (string, *models.AgentCapabilities, lang.Tag) {
	h.mu.RLock()
	node, caps, l, src := h.active[id], h.activeCaps[id], h.activeLang[id], h.activeSrc
	h.mu.RUnlock()
	if src == nil {
		return node, caps, l
	}
	current, grants, language, ok := src(id)
	if !ok {
		return "", nil, lang.Default
	}
	return current, grants, language
}

// SetPendingQuestions records the structured questions the agent raised this
// turn for (runID, nodeID). Replaces any prior pending set for that node.
func (h *Host) SetPendingQuestions(runID, nodeID string, qs []models.ReactQuestion) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending[runID] == nil {
		h.pending[runID] = map[string][]models.ReactQuestion{}
	}
	h.pending[runID][nodeID] = qs
}

// TakePendingQuestions returns and clears the pending questions for
// (runID, nodeID). Reading is destructive so a subsequent turn starts clean.
func (h *Host) TakePendingQuestions(runID, nodeID string) []models.ReactQuestion {
	h.mu.Lock()
	defer h.mu.Unlock()
	byNode := h.pending[runID]
	if byNode == nil {
		return nil
	}
	qs := byNode[nodeID]
	delete(byNode, nodeID)
	return qs
}

// SetPendingForms records plaintext forms the agent raised this turn via
// ask_form for (runID, nodeID). Replaces any prior pending set for that node.
func (h *Host) SetPendingForms(runID, nodeID string, forms []models.ReactForm) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pendingForms[runID] == nil {
		h.pendingForms[runID] = map[string][]models.ReactForm{}
	}
	h.pendingForms[runID][nodeID] = forms
}

// TakePendingForms returns and clears pending forms for (runID, nodeID).
func (h *Host) TakePendingForms(runID, nodeID string) []models.ReactForm {
	h.mu.Lock()
	defer h.mu.Unlock()
	byNode := h.pendingForms[runID]
	if byNode == nil {
		return nil
	}
	forms := byNode[nodeID]
	delete(byNode, nodeID)
	return forms
}

// Denial reasons reported by checkScope (also used as log values).
const (
	scopeUnknown  = "unknown_scope"
	scopeEnded    = "scope_ended"
	tokenMismatch = "token_mismatch"
)

// checkScope asks the owning ScopeSource whether token may act on runID.
// It returns "" when authorized, otherwise the denial reason.
func (h *Host) checkScope(runID, token string) string {
	h.mu.RLock()
	scopes := h.scopes
	h.mu.RUnlock()
	for _, src := range scopes {
		want, live, owned := src(runID)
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

// scopeLive reports whether runID's owner still grants access.
func (h *Host) scopeLive(runID string) bool {
	h.mu.RLock()
	scopes := h.scopes
	h.mu.RUnlock()
	for _, src := range scopes {
		if _, live, owned := src(runID); owned {
			return live
		}
	}
	return false
}

// authorize verifies token is bound to runID and its owner is still live.
func (h *Host) authorize(runID, token string) bool {
	return h.checkScope(runID, token) == ""
}

// ReleaseRun drops the in-memory state the host keeps for runID: tool
// sessions, active node, buffered outcomes / calls / questions and change
// stamps. It does not affect authorization. It is refused while the owner is
// still live, so a caller with the wrong timing cannot cut off a node that is
// executing; release only after the owner's ended state is persisted.
func (h *Host) ReleaseRun(runID, reason string) {
	if h.scopeLive(runID) {
		log.Warn().Str("run_id", runID).Str("reason", reason).Msg("mcp release refused: scope still live")
		return
	}
	h.mu.Lock()
	delete(h.active, runID)
	delete(h.activeCaps, runID)
	delete(h.activeLang, runID)
	delete(h.pending, runID)
	delete(h.pendingForms, runID)
	delete(h.calls, runID)
	h.closeToolSessionsLocked(runID)
	delete(h.toolsListGen, runID)
	h.mu.Unlock()
	log.Info().Str("run_id", runID).Str("reason", reason).Msg("mcp run released")
}

// WriteArtifact writes to the authenticated session. A missing kind is
// inferred from the extension. Image uploads use upload_image_artifact.
func (h *Host) WriteArtifact(runID, token, nodeID, name, content, kind string) (string, error) {
	if !h.authorize(runID, token) {
		return "", ErrUnauthorized
	}
	resolved, err := ResolveWriteArtifactKind(name, kind)
	if err != nil {
		return "", err
	}
	kind = resolved
	id, err := h.store.Save(runID, nodeID, name, kind, content)
	if err != nil {
		return "", err
	}
	h.mu.RLock()
	hook := h.afterWrite
	h.mu.RUnlock()
	if hook != nil {
		hook(runID, nodeID, name, content, kind)
	}
	return id, nil
}

// UploadImageArtifact persists a base64-encoded image under the run namespace.
// It bypasses write_artifact's kind=image rejection and is intended for the
// sandbox artifact-upload CLI (tools/call upload_image_artifact), not agents.
func (h *Host) UploadImageArtifact(runID, token, nodeID, name, content string) (string, error) {
	if !h.authorize(runID, token) {
		return "", ErrUnauthorized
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
	if strings.TrimSpace(nodeID) == "" {
		nodeID = "artifact-upload"
	}
	id, err := h.store.Save(runID, nodeID, name, "image", content)
	if err != nil {
		return "", err
	}
	h.mu.RLock()
	hook := h.afterWrite
	h.mu.RUnlock()
	if hook != nil {
		hook(runID, nodeID, name, content, "image")
	}
	return id, nil
}

// ReadArtifact returns a previously-written artifact within the same run.
func (h *Host) ReadArtifact(runID, token, name string) (string, error) {
	if !h.authorize(runID, token) {
		return "", ErrUnauthorized
	}
	if IsFeedbackArtifactName(name) {
		return "", errors.New("mcp: artifact not found")
	}
	if records, ok := h.store.(interface {
		LookupArtifact(string, string) (artifactapi.Artifact, bool)
	}); ok {
		a, found := records.LookupArtifact(runID, name)
		kind := models.ArtifactKind(a.Kind)
		if found && (kind == models.ArtifactKindImage || kind == models.ArtifactKindVideo || kind == models.ArtifactKindAudio || kind == models.ArtifactKindPDF || kind == models.ArtifactKindFile) {
			encoded, err := json.Marshal(artifactapi.Attachment{ArtifactID: a.ID, Revision: a.Revision, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes})
			return string(encoded), err
		}
	}
	content, ok := h.store.Get(runID, name)
	if !ok {
		return "", errors.New("mcp: artifact not found")
	}
	return content, nil
}

// ListArtifacts lists products of the current run. Historical feedback-ledger
// names are omitted, the same as files that were never stored.
func (h *Host) ListArtifacts(runID, token string) ([]ArtifactInfo, error) {
	if !h.authorize(runID, token) {
		return nil, ErrUnauthorized
	}
	in := h.store.List(runID)
	out := make([]ArtifactInfo, 0, len(in))
	for _, a := range in {
		if IsFeedbackArtifactName(a.Name) {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// NewToken mints a per-run MCP bearer token. crypto/rand failing is
// catastrophic and must never yield a weak/predictable (all-zero) token that
// would let any sandbox forge another run's identity — so we panic rather than
// silently degrade authorization.
func NewToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("mcp: crypto/rand unavailable, cannot mint run token: %v", err))
	}
	return hex.EncodeToString(b)
}
