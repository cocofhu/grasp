package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationopshttp "github.com/cocofhu/grasp/plugins/agent-loop/execution/httpapi"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/chatsocket"
	"github.com/cocofhu/grasp/plugins/http/mount"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
)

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

// ConversationUser shares the authenticated user lookup with conversation routes.
func (h *Handlers) ConversationUser() func(*gin.Context) (string, bool) {
	return h.conversationReady
}

func (h *Handlers) conversationReady(c *gin.Context) (string, bool) {
	if h.Conversation == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, conversationcodes.ConversationUnavailable, "conversation unavailable", nil))
		return "", false
	}
	if user := c.GetString(mount.DrawerUserKey); user != "" {
		return user, true
	}
	return h.sessionUser(c)
}

// OwnedSession resolves a session in the authenticated user's scope.
func (h *Handlers) OwnedSession(c *gin.Context, id string) (conversationapi.SessionRecord, bool) {
	user, ok := h.conversationReady(c)
	if !ok {
		return conversationapi.SessionRecord{}, false
	}
	session, err := h.Conversation.SessionRecord(id, user)
	if err != nil {
		writeError(c, err)
		return conversationapi.SessionRecord{}, false
	}
	return session, true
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
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, sandboxcodes.SandboxCapacityUnavailable, "sandbox capacity unavailable", nil))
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
	var in conversationopsapi.CreateInput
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
	artifacts := []attachments.Artifact{}
	if h.SessionArtifacts != nil {
		artifacts, err = h.SessionArtifacts.ReadableArtifacts(c.Request.Context(), sessionID)
		if err != nil {
			writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "failed to load artifacts", nil))
			return
		}
	}
	var preview *previewtypes.PreviewPort
	if sb.Running && sb.SessionID == sessionID {
		preview = h.activePreview(sessionID)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"sessionId": sessionID, "artifacts": artifacts, "previewArtifact": sb.PreviewArtifact, "preview": preview})
}

// PatchConversation handles PATCH /api/conversations/:id (title and avatar).
func (h *Handlers) PatchConversation(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body conversationapi.SessionPatch
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	row, err := h.Conversation.PatchSession(c.Request.Context(), c.Param("id"), user, body)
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
	ids, err := h.Conversation.DeleteChats(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "deletedSessionIds": ids})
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

// SearchConversationMessages searches published text in a visible project.
func (h *Handlers) SearchConversationMessages(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var in struct {
		ProjectID string `json:"projectId" binding:"required,max=191"`
		Query     string `json:"query" binding:"required,max=128"`
		Cursor    string `json:"cursor" binding:"max=191"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Query) == "" || strings.TrimSpace(in.ProjectID) == "" {
		writeError(c, errInvalidRequestBody)
		return
	}
	page, err := h.Conversation.SearchMessages(c.Request.Context(), user, in.ProjectID, in.Query, in.Cursor)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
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
	page, err := h.Conversation.MessageWindow(c.Request.Context(), c.Param("id"), user, cp.Cursor, c.Query("around"), cp.Limit)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// GetConversationEnv lists names and sources for internal diagnostics on an owned session.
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

// StartConversationTurn handles POST /api/conversations/:id/turns.
func (h *Handlers) StartConversationTurn(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var body conversationopsapi.TurnInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	body.Embedded = c.GetString(mount.DrawerUserKey) != ""
	if !validClientMessageID(body.ClientMessageID) {
		writeError(c, apperr.New(http.StatusBadRequest, conversationcodes.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
		return
	}
	id := c.Param("id")
	if body.Steer {
		outcome, err := h.Conversation.SubmitSteer(c.Request.Context(), id, user, body)
		if err != nil {
			writeErrorStatus(c, http.StatusConflict, err)
			return
		}
		c.JSON(http.StatusOK, conversationopsapi.QueueSteered{Steer: outcome})
		return
	}
	result, err := h.Conversation.QueueTurn(id, user, body)
	if err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusAccepted, result)
}

// CancelConversationTurn handles POST /api/conversations/:id/turns/cancel.
func (h *Handlers) CancelConversationTurn(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	var input conversationopsapi.CancelInput
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	result, err := h.Conversation.Cancel(c.Request.Context(), c.Param("id"), user, input)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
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
// Client frames: {"type":"cancel","turnId":"…","controlId":"…"}. Turns start via POST …/turns and keep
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
	var renew func() bool
	if message.IsProjectChat(id) {
		renew = func() bool {
			_, err := h.Conversation.SessionRecord(id, user)
			return err == nil
		}
	}
	chatsocket.Socket{
		Renew:    renew,
		Upgrader: socketUpgrader, ExpiresAt: expiresAt, SandboxID: sandboxID,
		Tickers: &h.tickers, Events: ch, Unsubscribe: unsub, Pump: pumpChatSubscription,
		Write: writeChatJSON, Cancel: func(input conversationopsapi.CancelInput) (conversationopsapi.CancelResult, error) {
			return h.Conversation.Cancel(c.Request.Context(), id, user, input)
		},
	}.Serve(c)
}

// ConversationReceipt resolves a request ID separately from a persisted turn ID.
func (h *Handlers) ConversationReceipt(c *gin.Context) {
	user, ok := h.conversationReady(c)
	if !ok {
		return
	}
	key := c.Param("clientMessageId")
	if !validClientMessageID(key) {
		writeError(c, apperr.New(http.StatusBadRequest, conversationcodes.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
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
		routes.GET("/projects/:projectId/previews", h.projectPreviews)
		routes.GET("/projects/:projectId/services", h.projectServices)
		routes.POST("/projects/:projectId/services", h.projectServices)
		routes.GET("/projects/:projectId/sandbox/metrics", h.projectMetrics)
		routes.GET("/projects/:projectId/sandbox/metrics/summary", h.projectMetrics)
		routes.PATCH("/projects/:projectId/preview-policy", h.previewPolicy)
	}
}

func validClientMessageID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil && len(id) == 36
}
