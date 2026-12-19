package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/apperr"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	conversationopshttp "github.com/cocofhu/grasp/internal/conversationops/httpapi"
	sessionapp "github.com/cocofhu/grasp/internal/conversationops/session"
	"github.com/cocofhu/grasp/internal/handlers/internal/chatsocket"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/plugin"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	repositoryapi "github.com/cocofhu/grasp/internal/repositories/api"
)

const conversationEmbedUserKey = "conversation_embed_user"

// sessionUser returns the signed-in username, or writes 401. Without auth the
// caller is "anonymous".
func (h *Handlers) sessionUser(c *gin.Context) (string, bool) {
	if h.Auth == nil {
		return "anonymous", true
	}
	sess, ok := auth.GetSession(c)
	if !ok {
		writeError(c, errAuthenticationRequired)
		return "", false
	}
	return sess.Username, true
}

func (h *Handlers) conversationReady(c *gin.Context) (string, bool) {
	if h.Conversation == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.ConversationUnavailable, "conversation unavailable", nil))
		return "", false
	}
	if user := c.GetString(conversationEmbedUserKey); user != "" {
		return user, true
	}
	return h.sessionUser(c)
}

// ListRepositories handles GET /api/repositories.
func (h *Handlers) ListRepositories(c *gin.Context) {
	if _, ok := h.conversationReady(c); !ok {
		return
	}
	rows, err := h.Conversation.Repositories().List()
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetRepository handles GET /api/repositories/:id.
func (h *Handlers) GetRepository(c *gin.Context) {
	if _, ok := h.conversationReady(c); !ok {
		return
	}
	p, err := h.Conversation.Repositories().Get(c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"repository": p, "activeSessions": h.Conversation.ActiveRepositorySessionCount(p.ID)})
}

// CreateRepository handles POST /api/repositories.
func (h *Handlers) CreateRepository(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var in repositoryapi.Input
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Conversation.Repositories().Create(in, user)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, p.ID, "create repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// UpdateRepository handles PUT /api/repositories/:id.
func (h *Handlers) UpdateRepository(c *gin.Context) {
	if _, ok := h.conversationReady(c); !ok {
		return
	}
	var in repositoryapi.Input
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Conversation.Repositories().Update(c.Param("id"), in)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, p.ID, "update repository", p.Name)
	c.JSON(http.StatusOK, p)
}

// DeleteRepository handles DELETE /api/repositories/:id.
func (h *Handlers) DeleteRepository(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	id := c.Param("id")
	if err := h.Conversation.Repositories().Delete(c.Request.Context(), id, user); err != nil {
		writeError(c, err)
		return
	}
	h.recordRepositoryAudit(c, id, "delete repository", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) recordRepositoryAudit(c *gin.Context, id, summary, name string) {
	h.recordAudit(auditapi.Record{
		Actor: h.auditActorFromContext(c), Action: models.AuditActionInstallationConfig,
		ResourceType: "repository", ResourceID: id, Outcome: string(models.AuditOutcomeOK),
		Summary: summary, Payload: map[string]any{"name": name},
	})
}

// ListConversations handles GET /api/conversations?status=active.
func (h *Handlers) ListConversations(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	rows, err := h.Conversation.List(c.Request.Context(), user, c.Query("status"))
	if err != nil {
		writeError(c, err)
		return
	}
	capacity, err := h.Sbx.Capacity()
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.SandboxCapacityUnavailable, "sandbox capacity unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"sessions": conversationopshttp.Sessions(rows), "maxSandboxes": capacity.Limit, "usedSandboxes": capacity.Used})
}

// CreateConversation handles POST /api/conversations.
func (h *Handlers) CreateConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var in sessionapp.ConversationCreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	v, err := h.Conversation.Create(c.Request.Context(), user, in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, conversationopshttp.Session(v))
}

// GetConversation handles GET /api/conversations/:id.
func (h *Handlers) GetConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	view, err := conversationopshttp.ReadSession(c.Request.Context(), h.Conversation, c.Param("id"), user, c.QueryArray("turnId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, view)
}

func (h *Handlers) GetConversationTaskInfo(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	info, err := h.Conversation.TaskInfo(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// GetConversationResources returns the artifacts and preview registrations for the
// current sandbox of an owned Conversation.
func (h *Handlers) GetConversationResources(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	sessionID := c.Param("id")
	sb, err := h.Conversation.SandboxResources(sessionID, user)
	if err != nil {
		writeError(c, err)
		return
	}
	artifacts := h.Arts.BySession(c.Request.Context(), sessionID)
	var preview *mcp.PreviewPort
	if sb.Running && sb.SessionID == sessionID {
		preview = h.activePreview(sessionID)
	}
	c.JSON(http.StatusOK, gin.H{"sessionId": sessionID, "artifacts": artifacts, "previewArtifact": sb.PreviewArtifact, "preview": preview})
}

// PatchConversation handles PATCH /api/conversations/:id (rename).
func (h *Handlers) PatchConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	row, err := h.Conversation.RenameSession(c.Param("id"), user, body.Title)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

// SetConversationModel handles POST /api/conversations/:id/model.
// Omitted settings stay unchanged. Explicit empty values restore the primary
// model or tool-default effort; the sandbox applies them at the next turn.
func (h *Handlers) SetConversationModel(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body struct {
		ModelID         *string `json:"modelId"`
		ConfigurationID *string `json:"configurationId"`
		ReasoningEffort *string `json:"reasoningEffort"`
		ServiceTier     *string `json:"serviceTier"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	v, err := h.Conversation.SetCurrentModelRouteSettings(c.Request.Context(), c.Param("id"), user, body.ConfigurationID, body.ModelID, body.ReasoningEffort, body.ServiceTier)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, conversationopshttp.Session(v))
}

// DeleteConversation handles DELETE /api/conversations/:id.
func (h *Handlers) DeleteConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	if err := h.Conversation.Delete(c.Request.Context(), c.Param("id"), user); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// CloseConversation handles POST /api/conversations/:id/close.
func (h *Handlers) CloseConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	v, err := h.Conversation.Close(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, conversationopshttp.Session(v))
}

// RestartConversation handles POST /api/conversations/:id/restart.
func (h *Handlers) RestartConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	v, err := h.Conversation.Restart(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, conversationopshttp.Session(v))
}

// ListConversationMessages handles GET /api/conversations/:id/messages.
func (h *Handlers) ListConversationMessages(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	// cursor/limit page the history from the newest message back; cursor is
	// the oldest message id the caller already has.
	cp, ok := parseCursorPagination(c)
	if !ok {
		return
	}
	page, err := h.Conversation.MessagePage(c.Param("id"), user, cp.Cursor, cp.Limit)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// GetConversationEnv handles GET /api/conversations/:id/env.
func (h *Handlers) GetConversationEnv(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	rows, err := h.Conversation.Env(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// ConversationReferenceScope resolves the scope of a session's @ picker, on the /api
// route and its embed twin, for the plugin handler that serves the search.
func (h *Handlers) ConversationReferenceScope(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		c.Abort()
		return
	}
	scope, err := h.Conversation.SessionReferenceScope(c.Param("id"), user)
	useReferenceScope(c, scope, err, writeError)
}

// LaunchReferenceScope resolves the scope of the launch composer: agent and
// repositories (comma separated ids) stand in for the session not created yet.
func (h *Handlers) LaunchReferenceScope(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		c.Abort()
		return
	}
	var repositories []string
	if raw := c.Query("repositories"); raw != "" {
		repositories = strings.Split(raw, ",")
	}
	scope, err := h.Conversation.LaunchReferenceScope(user, c.Query("agent"), repositories)
	useReferenceScope(c, scope, err, writeError)
}

// useReferenceScope ends the request with err, or passes scope to the plugin
// handler that serves the rest of it; fail writes errors in either case.
func useReferenceScope(c *gin.Context, scope refapi.Scope, err error, fail func(*gin.Context, error)) {
	if err != nil {
		fail(c, err)
		c.Abort()
		return
	}
	c.Request = c.Request.WithContext(plugin.WithClaim(c.Request.Context(), plugin.Claim[refapi.Scope]{
		Value: scope,
		Fail:  func(err error) { fail(c, err) },
	}))
}

// StartConversationTurn handles POST /api/conversations/:id/turns.
func (h *Handlers) StartConversationTurn(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body sessionapp.ConversationTurnInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if !validClientMessageID(body.ClientMessageID) {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
		return
	}
	id := c.Param("id")
	result, err := h.Conversation.QueueTurn(id, user, body)
	if err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	if body.Steer {
		outcome, err := h.Conversation.SteerQueued(c.Request.Context(), id, user, result.UserMsgID)
		if err != nil {
			writeErrorStatus(c, http.StatusConflict, err)
			return
		}
		c.JSON(http.StatusOK, conversationopsapi.QueueSteered{Steer: outcome})
		return
	}
	c.JSON(http.StatusOK, result)
}

// CancelConversationTurn handles POST /api/conversations/:id/turns/cancel.
func (h *Handlers) CancelConversationTurn(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	if err := h.Conversation.Cancel(c.Param("id"), user); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, conversationopsapi.QueueAcknowledged{OK: true})
}

// RemoveConversationQueued handles DELETE /api/conversations/:id/queue/:turnId.
func (h *Handlers) RemoveConversationQueued(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	if err := h.Conversation.RemoveQueued(c.Param("id"), user, c.Param("turnId")); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, conversationopsapi.QueueAcknowledged{OK: true})
}

// SteerConversationQueued handles POST /api/conversations/:id/queue/:turnId/steer:
// the pending turn is handled now. The response says whether it joined the
// running turn or runs next.
func (h *Handlers) SteerConversationQueued(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	outcome, err := h.Conversation.SteerQueued(c.Request.Context(), c.Param("id"), user, c.Param("turnId"))
	if err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, conversationopsapi.QueueSteered{Steer: outcome})
}

// ReorderConversationQueue handles PUT /api/conversations/:id/queue.
func (h *Handlers) ReorderConversationQueue(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body conversationopsapi.QueueOrder
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if err := h.Conversation.ReorderQueued(c.Param("id"), user, body.IDs); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, conversationopsapi.QueueAcknowledged{OK: true})
}

// Heartbeat so a half-open Conversation socket (peer gone, TCP still open) is closed
// and the page reconnects instead of sitting on a dead transcript.
const conversationWriteWait = 5 * time.Second

// ConversationChat is the Conversation WebSocket. It only subscribes:
//
//	{"type":"session","event":"queue_state|turn_begin|phase|status|turn_done|error",…}
//	{"type":"acp","data":<raw ACP frame>}
//
// Client frames: {"type":"cancel"}. Turns start via POST …/turns and keep
// running when the socket drops. Only a matching streamId lets after skip frames.
// A ping/pong heartbeat closes a half-open socket so the page reconnects
// and replays from the last seq.
func (h *Handlers) ConversationChat(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	h.serveConversationChat(c, user, upgrader, time.Time{}, 0)
}

func (h *Handlers) serveConversationChat(c *gin.Context, user string, socketUpgrader websocket.Upgrader, expiresAt time.Time, sandboxID uint) {
	id := c.Param("id")
	after := -1
	if v, err := strconv.Atoi(c.Query("after")); err == nil {
		after = v
	}
	ch, unsub, err := h.Conversation.Subscribe(id, user, after, c.Query("streamId"))
	if err != nil {
		writeError(c, err)
		return
	}
	chatsocket.Socket{
		Upgrader: socketUpgrader, ExpiresAt: expiresAt, SandboxID: sandboxID,
		Tickers: &h.tickers, Events: ch, Unsubscribe: unsub, Pump: pumpChatSubscription,
		Write: writeChatJSON, Cancel: func(string) error { return h.Conversation.Cancel(id, user) },
	}.Serve(c)
}

// ConversationReceipt resolves a request ID separately from a persisted turn ID.
func (h *Handlers) ConversationReceipt(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	key := c.Param("clientMessageId")
	if key == "" || !validClientMessageID(key) {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
		return
	}
	receipt, err := h.Conversation.MessageReceipt(c.Request.Context(), c.Param("id"), user, key)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, receipt)
}

func (h *Handlers) RegisterProjects(routes gin.IRoutes) {
	if h.Projects != nil {
		h.Projects.Register(routes, h.sessionUser, writeError)
	}
}

func validClientMessageID(id string) bool {
	if id == "" {
		return true
	}
	_, err := uuid.Parse(id)
	return err == nil && len(id) <= 64
}
