package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/previewrouting"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

var (
	errEmbedTicketFailed  = apperr.New(http.StatusInternalServerError, identitycodes.EmbedTicketFailed, "The embedded preview ticket could not be issued", nil)
	errEmbedTicketInvalid = apperr.New(http.StatusNotFound, identitycodes.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
	errInvalidRedeem      = apperr.New(http.StatusUnauthorized, identitycodes.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
	errEmbedUnavailable   = apperr.New(http.StatusServiceUnavailable, identitycodes.EmbedUnavailable, "embed unavailable", nil)
)

// headerEmbedRequest must accompany ticket redemption; a cross-site form
// cannot set it, and a cross-origin fetch that sets it needs a preflight this
// server never grants.
const headerEmbedRequest = "X-Grasp-Embed"

type embedTicketResponse struct {
	Ticket    string    `json:"ticket"`
	SessionID string    `json:"sessionId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// directPreviewOrigin returns the active direct preview origin ("" when none).
// Only this page may frame the chat drawer.
func (h *Handlers) directPreviewOrigin(sessionID string) string {
	if h.MCP == nil {
		return ""
	}
	p, ok := h.MCP.ActivePreview(sessionID)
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

// requireWeb keeps a headless product from serving stale assets or issuing
// credentials for an embedded page it cannot deliver.
func (h *Handlers) requireWeb(c *gin.Context) bool {
	if h.WebEnabled {
		return true
	}
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatus(http.StatusNotFound)
	return false
}

func (h *Handlers) issueEmbedTicket(c *gin.Context, claims shareapi.EmbedClaims) {
	ticket, exp, err := h.Embed.IssueTicket(c.Request.Context(), claims)
	if err != nil {
		writeError(c, errEmbedTicketFailed)
		return
	}
	c.JSON(http.StatusOK, embedTicketResponse{Ticket: ticket, SessionID: claims.SessionID, ExpiresAt: exp})
}

var sameOriginRequest = previewrouting.SameOriginRequest

type redeemEmbedBody struct {
	Ticket string `json:"ticket"`
}

// RedeemEmbedSession trades a ticket for a drawer bearer token.
// POST /embed-api/session
func (h *Handlers) RedeemEmbedSession(c *gin.Context) {
	if !h.requireWeb(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	if strings.TrimSpace(c.GetHeader(headerEmbedRequest)) != "1" || !sameOriginRequest(c) {
		writeError(c, errPublicCSRF)
		return
	}
	var body redeemEmbedBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if !previewrouting.TicketInRealm(c.Request.Context(), h.Embed, body.Ticket) {
		writeError(c, errInvalidRedeem)
		return
	}
	claims, token, exp, err := h.Embed.ExchangeTicket(c.Request.Context(), body.Ticket)
	if errors.Is(err, shareapi.ErrEmbedTicketSpent) {
		writeError(c, errInvalidRedeem)
		return
	}
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, identitycodes.EmbedSessionFailed, "The embedded session could not be opened", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":     token,
		"kind":      claims.Kind,
		"sessionId": claims.SessionID,

		"expiresAt": exp,
	})
}

// EmbedChatPage serves the SPA for the drawer, artifact modal, and image frame.
// Only the session's registered direct preview origins may frame it.
// GET /embed/sessions/:sessionId/chat
// GET /embed/sessions/:sessionId/artifacts
// GET /embed/sessions/:sessionId/image
// GET /embed/sessions/:sessionId/demo
func (h *Handlers) EmbedChatPage(c *gin.Context) {
	if !h.requireWeb(c) {
		return
	}
	previewrouting.ServeEmbedPage(c, h.directPreviewOrigin(c.Param("sessionId")))
}

// MCPEmbedOrigin lets the sandbox learn which Grasp origin serves the drawer
// for a ticket, without consuming it.
// GET /mcp/sessions/:sessionId/embed-origin?ticket=
func (h *Handlers) MCPEmbedOrigin(c *gin.Context) {
	sessionID := c.Param("sessionId")
	if h.MCP == nil || !h.MCP.AuthorizeSession(sessionID, bearer(c.GetHeader("Authorization"))) {
		writeError(c, errAuthenticationRequired)
		return
	}
	h.writeEmbedTicketOrigin(c, sessionID)
}

// EmbedTicketOrigin supports the sandbox injector when no artifact MCP
// credential was provisioned. The one-shot ticket is already a bearer for
// the drawer. This endpoint only reads its origin, scoped to the session.
func (h *Handlers) EmbedTicketOrigin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	h.writeEmbedTicketOrigin(c, c.Param("sessionId"))
}

func (h *Handlers) writeEmbedTicketOrigin(c *gin.Context, sessionID string) {
	if !h.requireWeb(c) {
		return
	}
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	body, ok := previewrouting.TicketOrigin(c, h.Embed, sessionID)
	if !ok {
		writeError(c, errEmbedTicketInvalid)
		return
	}
	c.JSON(http.StatusOK, body)
}
