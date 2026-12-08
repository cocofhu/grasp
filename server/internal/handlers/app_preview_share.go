package handlers

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/pagebridge"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

var (
	errDirectPreviewUnavailable = apperr.New(http.StatusConflict, apperr.DirectPreviewUnavailable, "no direct preview", nil)
	errShareLinkInactive        = apperr.New(http.StatusGone, apperr.ShareLinkInactive, "share link inactive", nil)
)

const (
	maxPreviewChatText       = 8 << 10
	maxPreviewAttachmentData = ((50 << 20) + 2) / 3 * 4
	maxPreviewChatRequest    = maxPreviewAttachmentData + (128 << 10)
)

// ManageAppPreviewShare mints or revokes a link to one registered app. Solo
// scope comes from the owned session, never from a caller-supplied run ID.
func (h *Handlers) ManageAppPreviewShare(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	if h.GateShare == nil || h.Preview == nil || h.MCP == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewUnavailable, "preview unavailable", nil))
		return
	}
	var body struct {
		Port     int    `json:"port"`
		ChatMode string `json:"chatMode"`
	}
	if c.ShouldBindJSON(&body) != nil || body.Port <= 0 || body.Port > 65535 ||
		(body.ChatMode != models.PreviewChatIsolated && body.ChatMode != models.PreviewChatMain) {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	if nodeID == "" {
		if h.Solo == nil {
			writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.SoloUnavailable, "solo unavailable", nil))
			return
		}
		sb, err := h.Solo.ResourceSandbox(runID, user)
		if err != nil {
			writeError(c, err)
			return
		}
		runID, nodeID = sb.RunID, "solo"
	} else if _, ok := h.Runs.Get(runID); !ok {
		writeError(c, errRunNotFound)
		return
	}
	sb, ok := h.appPreviewSandbox(runID, nodeID, body.Port)
	if !ok || (sb.Solo && c.Param("nodeId") != "") {
		writeError(c, apperr.New(http.StatusNotFound, apperr.PreviewNotRegistered, "preview not registered", nil))
		return
	}
	if c.Request.Method == http.MethodDelete {
		if err := h.GateShare.AppPreviews.RevokeAppPreview(c.Request.Context(), runID, nodeID, sb.ID, body.Port, body.ChatMode); err != nil {
			writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.PreviewShareRevokeFailed, "The preview link could not be revoked", nil))
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}
	if h.directAppPreviewURL(runID, nodeID, body.Port) == "" {
		writeError(c, errDirectPreviewUnavailable)
		return
	}
	iteration := 0
	if body.ChatMode == models.PreviewChatMain && !sb.Solo {
		state, active := h.workflowPreviewDialogue(runID, nodeID)
		if !active {
			writeError(c, errMainChatUnavailable)
			return
		}
		iteration = state.Iteration
	}
	result, err := h.GateShare.AppPreviews.CreateAppPreview(c.Request.Context(), runID, nodeID, sb.ID, body.Port, iteration, body.ChatMode, user, h.shareOrigin(c))
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.PreviewShareCreateFailed, "The preview link could not be created", nil))
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handlers) directAppPreviewURL(runID, nodeID string, port int) string {
	p, ok := h.MCP.ActivePreview(runID, nodeID)
	if ok && p.Port == port && p.Mode == mcp.PreviewModeDirect && originOf(p.DirectURL) != "" {
		return p.DirectURL
	}
	return ""
}

func (h *Handlers) appPreviewSandbox(runID, nodeID string, port int) (sandboxapi.PreviewBinding, bool) {
	if h.Preview == nil || h.MCP == nil {
		return sandboxapi.PreviewBinding{}, false
	}
	sb, ok := h.Preview.PreviewSandbox(runID, nodeID)
	if !ok || !sb.Running {
		return sandboxapi.PreviewBinding{}, false
	}
	reg, ok := h.MCP.ActivePreview(runID, nodeID)
	if ok && reg.Port == port && reg.Kind != models.PreviewPortKindURL && (reg.SandboxName == "" || reg.SandboxName == sb.Name) &&
		(reg.Host != "" || reg.SandboxName != "") {
		return sb, true
	}
	return sandboxapi.PreviewBinding{}, false
}

func (h *Handlers) sharedAppPreviewSandbox(link *shareapi.Link) (sandboxapi.PreviewBinding, bool) {
	sb, ok := h.appPreviewSandbox(link.RunID, link.NodeID, link.PreviewPort)
	if !ok || sb.ID != link.PreviewSandboxID {
		return sandboxapi.PreviewBinding{}, false
	}
	if sb.Solo {
		_, ok = h.Preview.SoloPreviewSession(link.RunID, link.CreatedBy)
	}
	return sb, ok
}

func (h *Handlers) publicAppShare(c *gin.Context) (*shareapi.Link, sandboxapi.PreviewBinding) {
	if h.GateShare == nil {
		writeLegacyError(c, errShareUnavailable, "unavailable", nil)
		return nil, sandboxapi.PreviewBinding{}
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return nil, sandboxapi.PreviewBinding{}
	}
	token := c.GetHeader(headerShareToken)
	link, ok := h.GateShare.AppPreviews.LookupAppPreview(c.Request.Context(), token)
	if !ok && h.Embed != nil {
		if claims, found := h.Embed.LookupSession(c.Request.Context(), token); found && claims.Kind == shareapi.EmbedAppPreview {
			link, ok = h.GateShare.AppPreviews.LookupAppPreviewByHash(c.Request.Context(), claims.ShareTokenHash)
			ok = ok && link.RunID == claims.RunID && link.NodeID == claims.NodeID
		}
	}
	if ok {
		if sb, active := h.sharedAppPreviewSandbox(link); active {
			return link, sb
		}
	}
	writeError(c, errShareLinkInactive)
	return nil, sandboxapi.PreviewBinding{}
}

// PublicAppPreviewOpen exchanges the share link for a one-shot drawer ticket.
// Only the short-lived ticket crosses to the app origin.
func (h *Handlers) PublicAppPreviewOpen(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketTicket) {
		return
	}
	if h.GateShare == nil || h.Embed == nil {
		writeLegacyError(c, errShareUnavailable, "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	link, ok := h.GateShare.AppPreviews.LookupAppPreview(c.Request.Context(), c.GetHeader(headerShareToken))
	if !ok {
		writeError(c, errShareLinkInactive)
		return
	}
	if _, active := h.sharedAppPreviewSandbox(link); !active {
		writeError(c, errShareLinkInactive)
		return
	}
	direct := h.directAppPreviewURL(link.RunID, link.NodeID, link.PreviewPort)
	if direct == "" {
		writeError(c, errDirectPreviewUnavailable)
		return
	}
	claims := shareapi.EmbedClaims{
		Kind: shareapi.EmbedAppPreview, RunID: link.RunID, NodeID: link.NodeID,
		ShareTokenHash: link.TokenHash, GraspOrigin: h.embedGraspOrigin(c),
	}
	ticket, exp, err := h.Embed.IssueTicket(c.Request.Context(), claims)
	if err != nil {
		writeError(c, errEmbedTicketFailed)
		return
	}
	c.JSON(http.StatusOK, struct {
		embedTicketResponse
		DirectURL string `json:"directUrl"`
	}{embedTicketResponse{Ticket: ticket, RunID: claims.RunID, NodeID: claims.NodeID, ExpiresAt: exp}, direct})
}

func (h *Handlers) PublicAppPreviewSession(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketTicket) {
		return
	}
	link, sb := h.publicAppShare(c)
	if link == nil {
		return
	}
	if h.GateShareTickets == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewTicketUnavailable, "Preview tickets are unavailable", nil), "unavailable", nil)
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
	}
	if c.ShouldBindJSON(&body) != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	ticket := body.Ticket
	if !h.GateShareTickets.Refresh(c.Request.Context(), ticket, link.TokenHash) {
		issued, _, err := h.GateShareTickets.Issue(c.Request.Context(), link.TokenHash, link.RunID, link.NodeID, link.PreviewPort, shareapi.PurposeAPI)
		if err != nil {
			writeLegacyError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.PreviewTicketFailed, "The preview ticket could not be issued", nil), "unavailable", nil)
			return
		}
		ticket = issued
	}
	c.JSON(http.StatusOK, gin.H{
		"ticket": ticket, "chatMode": link.PreviewChatMode, "agentName": sb.Profile,
		"iframePath": fmt.Sprintf("/public/approvals/preview-api/%s/", ticket),
	})
}

func (h *Handlers) workflowPreviewDialogue(runID, nodeID string) (engine.DialogueState, bool) {
	run, ok := h.Runs.Get(runID)
	if h.Eng == nil || !ok || run.Status != models.RunStatusWaitingHuman || !sharefacts.IsShareableReviewSession(h.Runs.EffectiveNode(run, nodeID)) {
		return engine.DialogueState{}, false
	}
	state, ok := h.Eng.DialogueSnapshot(runID, nodeID)
	return state, ok && !state.Done && !state.Observe && state.Iteration > 0
}

type sharedPreviewRow struct {
	ContextCommand string                           `json:"contextCommand,omitempty"`
	ID             string                           `json:"id"`
	Role           models.SoloMessageRole           `json:"role"`
	Text           string                           `json:"text"`
	At             string                           `json:"at,omitempty"`
	Streaming      bool                             `json:"streaming,omitempty"`
	Thought        string                           `json:"thought,omitempty"`
	Tools          []models.ReactTool               `json:"tools,omitempty"`
	Parts          []models.AcpPart                 `json:"parts,omitempty"`
	StartedAt      string                           `json:"startedAt,omitempty"`
	EndedAt        string                           `json:"endedAt,omitempty"`
	Interrupted    bool                             `json:"interrupted,omitempty"`
	Annotations    []gateshare.PreviewAnnotation    `json:"annotations,omitempty"`
	Images         []models.PromptImage             `json:"images,omitempty"`
	References     []models.MessageReference        `json:"references,omitempty"`
	Execution      *gateshare.PreviewReplyExecution `json:"execution,omitempty"`
	Usage          *models.TokenUsage               `json:"usage,omitempty"`
	UsageByModel   models.TokenUsageByModel         `json:"usageByModel,omitempty"`
	DurationMs     int64                            `json:"durationMs,omitempty"`
}

type previewChatMessage struct {
	Text        string                   `json:"text"`
	Annotations []models.ReactAnnotation `json:"annotations"`
	Images      []models.PromptImage     `json:"images"`
	References  []refapi.ReferenceInput  `json:"references"`
}

func (m *previewChatMessage) normalize() bool {
	m.Text = strings.TrimSpace(m.Text)
	m.Annotations = models.NormalizePreviewPicks(m.Annotations, 4)
	total := 0
	for _, image := range m.Images {
		length := len(image.Data)
		padding := length - len(strings.TrimRight(image.Data, "="))
		if image.Ref != "" || length == 0 || length%4 != 0 || padding > 2 {
			return false
		}
		total += base64.StdEncoding.DecodedLen(length) - padding
	}
	return total <= 50<<20 && len(m.Images) <= 16 && len(m.References) <= 5 &&
		len(m.Text) <= maxPreviewChatText && (m.Text != "" || len(m.Annotations)+len(m.Images)+len(m.References) > 0)
}

// PublicAppPreviewMainChat shares the original transcript and turn queue.
// Its credential cannot confirm a workflow, edit settings or access other APIs.
func (h *Handlers) PublicAppPreviewMainChat(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	link, sb := h.publicAppShare(c)
	if link == nil {
		return
	}
	if link.PreviewChatMode != models.PreviewChatMain {
		writeError(c, errMainChatPrivate)
		return
	}
	solo := sb.Solo
	var state engine.DialogueState
	if !solo {
		var active bool
		state, active = h.workflowPreviewDialogue(link.RunID, link.NodeID)
		if !active || state.Iteration != link.Iteration {
			writeError(c, errMainChatUnavailable)
			return
		}
	} else if h.Solo == nil {
		writeLegacyError(c, errSoloUnavailable, "unavailable", nil)
		return
	}
	if c.Request.Method == http.MethodGet {
		result, err := h.appPreviewMainHistory(link, sb)
		if err != nil {
			writePreviewMainError(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
		return
	}
	var body previewChatMessage
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPreviewChatRequest)
	if c.ShouldBindJSON(&body) != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	if !body.normalize() {
		writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.PreviewMessageInvalid, "The preview message is empty or exceeds the attachment or text limits", nil), "invalid_message", nil)
		return
	}
	if h.Shutdown != nil && h.Shutdown.IsDraining() {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ServerHalting, "The server is shutting down. Try again after it restarts", nil), "unavailable", nil)
		return
	}
	refs, err := h.prepareAppPreviewReferences(c.Request.Context(), link, sb, body.References)
	if err != nil {
		writePublicServiceError(c, http.StatusBadRequest, err)
		return
	}
	if solo {
		err = h.Solo.SendPreview(sb.ThreadID, link.CreatedBy, body.Text, body.Images, refs, body.Annotations)
	} else {
		owner := pagebridge.TokenOwner("preview", link.TokenHash)
		err = h.Eng.EnqueuePreviewShareTurn(owner, link.RunID, link.NodeID, body.Text, body.Images, body.Annotations, refs, link.Iteration)
	}
	if err != nil {
		writeError(c, apperr.New(http.StatusConflict, apperr.PreviewMessageNotQueued, "message not queued", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) activeAppPreviewTicket(ctx context.Context, claims *shareapi.PreviewTicket) (*shareapi.Link, sandboxapi.PreviewBinding) {
	if claims == nil || claims.Purpose != shareapi.PurposeAPI || h.GateShare == nil {
		return nil, sandboxapi.PreviewBinding{}
	}
	link, err := h.GateShare.Approval.LoadLinkByTokenHash(ctx, claims.TokenHash)
	if err != nil || link == nil || link.Kind != shareapi.KindAppPreview ||
		link.RevokedAt != nil || link.UsedAt != nil || !time.Now().Before(link.ExpiresAt) ||
		link.RunID != claims.RunID || link.NodeID != claims.NodeID || link.PreviewPort != claims.Port {
		return nil, sandboxapi.PreviewBinding{}
	}
	if sb, ok := h.sharedAppPreviewSandbox(link); ok {
		return link, sb
	}
	return nil, sandboxapi.PreviewBinding{}
}
