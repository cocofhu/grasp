package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/handlers/internal/runview"
	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/plugin"
	projectapi "github.com/cocofhu/grasp/internal/project/api"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	soloflowapi "github.com/cocofhu/grasp/internal/soloflow/api"
	soloflowhttp "github.com/cocofhu/grasp/internal/soloflow/httpapi"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const soloEmbedUserKey = "solo_embed_user"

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

// Desktop WebSockets are outside the API group. Bind their cookie before
// checking workflow ownership. A display name fallback cannot prove login.
func (h *Handlers) workflowSessionUser(c *gin.Context) (string, bool) {
	if _, bound := auth.GetSession(c); !bound && h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return "", false
		}
	}
	return h.sessionUser(c)
}

func (h *Handlers) soloReady(c *gin.Context) (string, bool) {
	if h.Solo == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.SoloUnavailable, "solo unavailable", nil))
		return "", false
	}
	if user := c.GetString(soloEmbedUserKey); user != "" {
		return user, true
	}
	if access, ok := workflowchat.From(c); ok {
		return access.Owner, true
	}
	return h.sessionUser(c)
}

// ListProjects handles GET /api/projects.
func (h *Handlers) ListProjects(c *gin.Context) {
	if _, ok := h.soloReady(c); !ok {
		return
	}
	rows, err := h.Solo.Projects().List()
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetProject handles GET /api/projects/:id.
func (h *Handlers) GetProject(c *gin.Context) {
	if _, ok := h.soloReady(c); !ok {
		return
	}
	p, err := h.Solo.Projects().Get(c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"project": p, "activeSessions": h.Solo.ActiveProjectSessionCount(p.ID)})
}

// CreateProject handles POST /api/projects.
func (h *Handlers) CreateProject(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	var in projectapi.Input
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Solo.Projects().Create(in, user)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordProjectAudit(c, p.ID, "create project", p.Name)
	c.JSON(http.StatusOK, p)
}

// UpdateProject handles PUT /api/projects/:id.
func (h *Handlers) UpdateProject(c *gin.Context) {
	if _, ok := h.soloReady(c); !ok {
		return
	}
	var in projectapi.Input
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Solo.Projects().Update(c.Param("id"), in)
	if err != nil {
		writeError(c, err)
		return
	}
	h.recordProjectAudit(c, p.ID, "update project", p.Name)
	c.JSON(http.StatusOK, p)
}

// DeleteProject handles DELETE /api/projects/:id.
func (h *Handlers) DeleteProject(c *gin.Context) {
	if _, ok := h.soloReady(c); !ok {
		return
	}
	id := c.Param("id")
	if err := h.Solo.Projects().Delete(id); err != nil {
		writeError(c, err)
		return
	}
	h.recordProjectAudit(c, id, "delete project", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) recordProjectAudit(c *gin.Context, id, summary, name string) {
	h.recordAudit(auditapi.Record{
		Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig,
		ResourceType: "project", ResourceID: id, Outcome: string(models.AuditOutcomeOK),
		Summary: summary, Payload: map[string]any{"name": name},
	})
}

// ListSoloSessions handles GET /api/solo/sessions?status=active.
func (h *Handlers) ListSoloSessions(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	rows, err := h.Solo.List(c.Request.Context(), user, c.Query("status"))
	if err != nil {
		writeError(c, err)
		return
	}
	capacity, err := h.Sbx.Capacity()
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.SandboxCapacityUnavailable, "sandbox capacity unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"sessions": soloflowhttp.Sessions(rows), "maxSandboxes": capacity.Limit, "usedSandboxes": capacity.Used})
}

// CreateSoloSession handles POST /api/solo/sessions.
func (h *Handlers) CreateSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	var in solosession.SoloCreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	v, err := h.Solo.Create(c.Request.Context(), user, in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// GetSoloSession handles GET /api/solo/sessions/:id.
func (h *Handlers) GetSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Get(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

func (h *Handlers) GetSoloTaskInfo(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	info, err := h.Solo.TaskInfo(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, info)
}

// GetSoloResources returns the artifacts and preview registrations for the
// current sandbox of an owned Solo session.
func (h *Handlers) GetSoloResources(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	sb, err := h.Solo.SandboxResources(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	access, scoped := workflowchat.From(c)
	if scoped {
		sb.RunID = access.Run.ID
	}
	artifacts := runview.SessionArtifacts(c.Request.Context(), h.Arts, c.Param("id"), sb.RunID, scoped)
	var preview *mcp.PreviewPort
	if sb.RunID != "" && sb.Running {
		preview = h.activePreview(sb.RunID, models.SoloNodeID)
		if preview == nil && scoped {
			preview = h.activePreview(sb.RunID, access.Run.SessionFlow.NodeID)
		}
	}
	c.JSON(http.StatusOK, gin.H{"runId": sb.RunID, "artifacts": artifacts, "previewArtifact": sb.PreviewArtifact, "preview": preview})
}

// PatchSoloSession handles PATCH /api/solo/sessions/:id (rename).
func (h *Handlers) PatchSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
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
	row, err := h.Solo.RenameSession(c.Param("id"), user, body.Title)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

type keepAliveBody struct {
	KeepAlive *bool `json:"keepAlive"`
}

func bindKeepAlive(c *gin.Context) (bool, bool) {
	var body keepAliveBody
	if err := c.ShouldBindJSON(&body); err != nil || body.KeepAlive == nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.KeepAliveRequired, "keepAlive (boolean) is required", nil))
		return false, false
	}
	return *body.KeepAlive, true
}

// SetSoloKeepAlive handles PUT /api/solo/sessions/:id/keep-alive.
func (h *Handlers) SetSoloKeepAlive(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	on, ok := bindKeepAlive(c)
	if !ok {
		return
	}
	v, err := h.Solo.SetKeepAlive(c.Request.Context(), c.Param("id"), user, on)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// SetSoloSessionModel handles POST /api/solo/sessions/:id/model.
// Omitted settings stay unchanged. Explicit empty values restore the primary
// model or tool-default effort; the sandbox applies them at the next turn.
func (h *Handlers) SetSoloSessionModel(c *gin.Context) {
	user, ok := h.soloReady(c)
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
	v, err := h.Solo.SetCurrentModelRouteSettings(c.Request.Context(), c.Param("id"), user, body.ConfigurationID, body.ModelID, body.ReasoningEffort, body.ServiceTier)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// DeleteSoloSession handles DELETE /api/solo/sessions/:id.
func (h *Handlers) DeleteSoloSession(c *gin.Context) {
	if _, scoped := workflowchat.From(c); scoped {
		writeErrorStatus(c, http.StatusConflict, prompts.NewError(prompts.SessionFlowDeleteWithRun, nil))
		return
	}
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	if err := h.Solo.Delete(c.Request.Context(), c.Param("id"), user); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// CloseSoloSession handles POST /api/solo/sessions/:id/close.
func (h *Handlers) CloseSoloSession(c *gin.Context) {
	if access, scoped := workflowchat.From(c); scoped && !access.Run.Status.IsTerminal() {
		if err := h.Eng.Cancel(access.Run.ID); err != nil {
			writeError(c, err)
			return
		}
		h.GetSoloSession(c)
		return
	}
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Close(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// StopSoloSession handles POST /api/solo/sessions/:id/stop.
func (h *Handlers) StopSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Stop(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// WakeSoloSession handles POST /api/solo/sessions/:id/wake.
func (h *Handlers) WakeSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Wake(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// ResumeSoloSession handles POST /api/solo/sessions/:id/resume.
func (h *Handlers) ResumeSoloSession(c *gin.Context) {
	if c.Request.Body != nil {
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
		decoder.DisallowUnknownFields()
		err := decoder.Decode(&struct{}{})
		if err != nil && err != io.EOF {
			writeError(c, apperr.New(http.StatusBadRequest, apperr.ResumeOptionsInvalid, "resume always uses the latest successful backup; no options accepted", nil))
			return
		}
		if err == nil && decoder.Decode(new(any)) != io.EOF {
			writeError(c, errInvalidRequestBody)
			return
		}
	}
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Resume(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// RestartSoloSession handles POST /api/solo/sessions/:id/restart.
func (h *Handlers) RestartSoloSession(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	v, err := h.Solo.Restart(c.Request.Context(), c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowhttp.Session(v))
}

// ListSoloMessages handles GET /api/solo/sessions/:id/messages.
func (h *Handlers) ListSoloMessages(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	// cursor/limit page the history from the newest message back; cursor is
	// the oldest message id the caller already has.
	cp, ok := parseCursorPagination(c)
	if !ok {
		return
	}
	if cp.Active {
		page, err := h.Solo.MessagePage(c.Param("id"), user, cp.Cursor, cp.Limit)
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, soloflowhttp.MessagePage(page))
		return
	}
	rows, err := h.Solo.Transcript(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetSoloEnv handles GET /api/solo/sessions/:id/env.
func (h *Handlers) GetSoloEnv(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	rows, err := h.Solo.Env(c.Param("id"), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// SoloReferenceScope resolves the scope of a session's @ picker, on the /api
// route and its embed twin, for the plugin handler that serves the search.
func (h *Handlers) SoloReferenceScope(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		c.Abort()
		return
	}
	scope, err := h.Solo.SessionReferenceScope(c.Param("id"), user)
	useReferenceScope(c, scope, err, writeError)
}

// LaunchReferenceScope resolves the scope of the launch composer: agent and
// projects (comma separated ids) stand in for the session not created yet.
func (h *Handlers) LaunchReferenceScope(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		c.Abort()
		return
	}
	var projects []string
	if raw := c.Query("projects"); raw != "" {
		projects = strings.Split(raw, ",")
	}
	scope, err := h.Solo.LaunchReferenceScope(user, c.Query("agent"), projects)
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

type soloTurnRequest struct {
	Text        string                   `json:"text"`
	Images      []models.PromptImage     `json:"images"`
	Annotations []models.ReactAnnotation `json:"annotations"`
	References  []refapi.ReferenceInput  `json:"references"`
	// Steer handles the turn now instead of in queue order.
	Steer bool `json:"steer"`
}

// StartSoloTurn handles POST /api/solo/sessions/:id/turns.
func (h *Handlers) StartSoloTurn(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	var body soloTurnRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if access, scoped := workflowchat.From(c); scoped {
		h.workflowSoloTurn(c, access, body)
		return
	}
	if body.Steer {
		outcome, err := h.Solo.SendAndSteer(c.Request.Context(), c.Param("id"), user, body.Text, body.Images, body.References, body.Annotations...)
		if err != nil {
			writeErrorStatus(c, http.StatusConflict, err)
			return
		}
		c.JSON(http.StatusOK, soloflowapi.QueueSteered{Steer: outcome})
		return
	}
	waiting, err := h.Solo.SendWithReferences(c.Param("id"), user, body.Text, body.Images, body.References, body.Annotations...)
	if err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, soloflowapi.TurnWaiting{Waiting: waiting})
}

// CancelSoloTurn handles POST /api/solo/sessions/:id/turns/cancel.
func (h *Handlers) CancelSoloTurn(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	if err := h.cancelSoloSessionTurn(c, c.Param("id"), user); err != nil {
		var changed *prompts.Error
		if errors.As(err, &changed) && changed.Key == prompts.SessionFlowVisitChanged {
			writeErrorStatus(c, http.StatusConflict, err)
			return
		}
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, soloflowapi.QueueAcknowledged{OK: true})
}

// RemoveSoloQueued handles DELETE /api/solo/sessions/:id/queue/:turnId.
func (h *Handlers) RemoveSoloQueued(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	if err := h.Solo.RemoveQueued(c.Param("id"), user, c.Param("turnId")); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, soloflowapi.QueueAcknowledged{OK: true})
}

// SteerSoloQueued handles POST /api/solo/sessions/:id/queue/:turnId/steer:
// the pending turn is handled now. The response says whether it joined the
// running turn or runs next.
func (h *Handlers) SteerSoloQueued(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	outcome, err := h.Solo.SteerQueued(c.Request.Context(), c.Param("id"), user, c.Param("turnId"))
	if err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, soloflowapi.QueueSteered{Steer: outcome})
}

// ReorderSoloQueue handles PUT /api/solo/sessions/:id/queue.
func (h *Handlers) ReorderSoloQueue(c *gin.Context) {
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	var body soloflowapi.QueueOrder
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if err := h.Solo.ReorderQueued(c.Param("id"), user, body.IDs); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, soloflowapi.QueueAcknowledged{OK: true})
}

// Heartbeat so a half-open Solo socket (peer gone, TCP still open) is closed
// and the page reconnects instead of sitting on a dead transcript.
const soloWriteWait = 5 * time.Second

// SoloChat is the Solo session WebSocket. It only subscribes:
//
//	{"type":"session","event":"queue_state|turn_begin|phase|status|turn_done|error",…}
//	{"type":"acp","data":<raw ACP frame>}
//
// Client frames: {"type":"cancel"}. Turns start via POST …/turns and keep
// running when the socket drops. ?after=<seq> skips frames already seen.
// A ping/pong heartbeat closes a half-open socket so the page reconnects
// and replays from the last seq.
func (h *Handlers) SoloChat(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	user, ok := h.soloReady(c)
	if !ok {
		return
	}
	h.serveSoloChat(c, user, upgrader, time.Time{}, 0)
}

func (h *Handlers) serveSoloChat(c *gin.Context, user string, socketUpgrader websocket.Upgrader, expiresAt time.Time, sandboxID uint) {
	id := c.Param("id")
	after := -1
	if v, err := strconv.Atoi(c.Query("after")); err == nil {
		after = v
	}
	ch, unsub, err := h.Solo.Subscribe(id, user, after)
	if err != nil {
		writeError(c, err)
		return
	}
	workflowchat.Socket{
		Upgrader: socketUpgrader, ExpiresAt: expiresAt, SandboxID: sandboxID,
		Tickers: &h.tickers, Events: ch, Unsubscribe: unsub, Pump: pumpChatSubscription,
		Write: writeChatJSON, Cancel: h.soloSocketCancel(c, id, user),
	}.Serve(c)
}
