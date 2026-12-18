package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/handlers/internal/previewrouting"
	"github.com/cocofhu/grasp/internal/mcp"

	"github.com/cocofhu/grasp/internal/share"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gin-gonic/gin"
)

var (
	errEmbedTicketFailed  = apperr.New(http.StatusInternalServerError, apperr.EmbedTicketFailed, "The embedded preview ticket could not be issued", nil)
	errEmbedTicketInvalid = apperr.New(http.StatusNotFound, apperr.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
	errInvalidRedeem      = apperr.New(http.StatusUnauthorized, apperr.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
	errEmbedUnavailable   = apperr.New(http.StatusServiceUnavailable, apperr.EmbedUnavailable, "embed unavailable", nil)
)

// headerEmbedRequest must accompany ticket redemption; a cross-site form
// cannot set it, and a cross-origin fetch that sets it needs a preflight this
// server never grants.
const headerEmbedRequest = "X-Grasp-Embed"

type embedTicketResponse struct {
	Ticket    string    `json:"ticket"`
	RunID     string    `json:"runId"`
	NodeID    string    `json:"nodeId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// directPreviewOrigin returns the active direct preview origin ("" when none).
// Only this page may frame the chat drawer.
func (h *Handlers) directPreviewOrigin(runID, nodeID string) string {
	if h.MCP == nil {
		return ""
	}
	p, ok := h.MCP.ActivePreview(runID, nodeID)
	if !ok || p.Mode != mcp.PreviewModeDirect || !h.privatePreviewBound(p) {
		return ""
	}
	return originOf(p.DirectURL)
}

var originOf = previewrouting.OriginOf

// embedGraspOrigin is the browser-facing origin that minted the ticket. The
// browser sets Origin on this same-origin POST; fall back to Host otherwise.
func (h *Handlers) embedGraspOrigin(c *gin.Context) string {
	if o := originOf(c.GetHeader("Origin")); o != "" {
		return o
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if fwd := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))); fwd == httpSchemeHTTP || fwd == httpSchemeHTTPS {
		scheme = fwd
	}
	return originOf(scheme + "://" + c.Request.Host)
}

func (h *Handlers) issueEmbedTicket(c *gin.Context, claims shareapi.EmbedClaims) {
	ticket, exp, err := h.Embed.IssueTicket(c.Request.Context(), claims)
	if err != nil {
		writeError(c, errEmbedTicketFailed)
		return
	}
	c.JSON(http.StatusOK, embedTicketResponse{Ticket: ticket, RunID: claims.RunID, NodeID: claims.NodeID, ExpiresAt: exp})
}

var sameOriginRequest = previewrouting.SameOriginRequest

type redeemEmbedBody struct {
	Ticket string `json:"ticket"`
}

// RedeemEmbedSession trades a ticket for a drawer bearer token.
// POST /embed-api/session
func (h *Handlers) RedeemEmbedSession(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	if strings.TrimSpace(c.GetHeader(headerEmbedRequest)) != "1" || !sameOriginRequest(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	var body redeemEmbedBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	if !previewrouting.TicketInRealm(c.Request.Context(), h.Embed, body.Ticket) {
		writeLegacyError(c, errInvalidRedeem, "invalid_ticket", nil)
		return
	}
	claims, token, exp, err := h.Embed.ExchangeTicket(c.Request.Context(), body.Ticket)
	if errors.Is(err, share.ErrEmbedTicketSpent) {
		writeLegacyError(c, errInvalidRedeem, "invalid_ticket", nil)
		return
	}
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.EmbedSessionFailed, "The embedded session could not be opened", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":     token,
		"kind":      claims.Kind,
		"runId":     claims.RunID,
		"nodeId":    claims.NodeID,
		"expiresAt": exp,
	})
}

// EmbedChatPage serves the SPA for the drawer, artifact modal, and image frame.
// Only the node's registered direct preview origins may frame it.
// GET /embed/runs/:runId/nodes/:nodeId/chat
// GET /embed/runs/:runId/nodes/:nodeId/artifacts
// GET /embed/runs/:runId/nodes/:nodeId/image
// GET /embed/runs/:runId/nodes/:nodeId/demo
func (h *Handlers) EmbedChatPage(c *gin.Context) {
	previewrouting.ServeEmbedPage(c, h.directPreviewOrigin(mcpSessionParam(c), c.Param("nodeId")))
}

// MCPEmbedOrigin lets the sandbox learn which Grasp origin serves the drawer
// for a ticket, without consuming it.
// GET /mcp/sessions/:sessionId/embed-origin?ticket=&nodeId=
func (h *Handlers) MCPEmbedOrigin(c *gin.Context) {
	runID := mcpSessionParam(c)
	if h.MCP == nil || !h.MCP.AuthorizeRun(runID, bearer(c.GetHeader("Authorization"))) {
		writeError(c, errAuthenticationRequired)
		return
	}
	h.writeEmbedTicketOrigin(c, runID, strings.TrimSpace(c.Query("nodeId")))
}

// EmbedTicketOrigin supports the sandbox injector when no artifact MCP
// credential was provisioned. The one-shot ticket is already a bearer for
// the drawer. This endpoint only reads its origin, scoped to the run and node.
func (h *Handlers) EmbedTicketOrigin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	nodeID := strings.TrimSpace(c.Query("nodeId"))
	if nodeID == "" {
		writeLegacyError(c, errEmbedTicketInvalid, "invalid_ticket", nil)
		return
	}
	h.writeEmbedTicketOrigin(c, mcpSessionParam(c), nodeID)
}

func (h *Handlers) writeEmbedTicketOrigin(c *gin.Context, runID, nodeID string) {
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	body, ok := previewrouting.TicketOrigin(c, h.Embed, runID, nodeID)
	if !ok {
		writeLegacyError(c, errEmbedTicketInvalid, "invalid_ticket", nil)
		return
	}
	c.JSON(http.StatusOK, body)
}
