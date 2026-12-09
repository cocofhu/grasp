package handlers

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"

	"github.com/cocofhu/grasp/internal/share"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gin-gonic/gin"
)

var (
	errEmbedTicketFailed  = apperr.New(http.StatusInternalServerError, apperr.EmbedTicketFailed, "The embedded preview ticket could not be issued", nil)
	errEmbedTicketInvalid = apperr.New(http.StatusNotFound, apperr.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil)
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
	if !ok || p.Mode != mcp.PreviewModeDirect {
		return ""
	}
	return originOf(p.DirectURL)
}

func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != httpSchemeHTTP && u.Scheme != httpSchemeHTTPS) {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// embedGraspOrigin is the browser-facing origin that minted the ticket. The
// browser sets Origin on this same-origin POST; fall back to Host otherwise.
func (h *Handlers) embedGraspOrigin(c *gin.Context) string {
	if o := originOf(c.GetHeader("Origin")); o != "" {
		return o
	}
	return h.shareOrigin(c)
}

func (h *Handlers) embedTargetReady(runID, nodeID string) *apperr.Error {
	run, ok := h.Runs.Get(runID)
	if !ok {
		return apperr.New(http.StatusNotFound, apperr.RunNotFound, "run not found", nil)
	}
	if run.Status.IsTerminal() {
		return apperr.New(http.StatusConflict, apperr.RunEnded, "run finished", nil)
	}
	n := h.Runs.EffectiveNode(run, nodeID)
	if n == nil || !models.PreviewCapableNode(n.Caps) || !sharefacts.IsShareableReviewSession(n) {
		return apperr.New(http.StatusBadRequest, apperr.NodePreviewChatUnsupported, "node has no preview chat", nil)
	}
	if h.directPreviewOrigin(runID, nodeID) == "" {
		return apperr.New(http.StatusConflict, apperr.DirectPreviewUnavailable, "no direct preview", nil)
	}
	return nil
}

// CreateEmbedTicket mints a drawer ticket for the logged-in user.
// POST /api/runs/:id/nodes/:nodeId/embed-ticket
func (h *Handlers) CreateEmbedTicket(c *gin.Context) {
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	if err := h.embedTargetReady(runID, nodeID); err != nil {
		writeError(c, err)
		return
	}
	user := strings.TrimSpace(c.GetString("auth_username"))
	if user == "" {
		writeError(c, errAuthenticationRequired)
		return
	}
	h.issueEmbedTicket(c, shareapi.EmbedClaims{
		Kind:        shareapi.EmbedSession,
		RunID:       runID,
		NodeID:      nodeID,
		Username:    user,
		GraspOrigin: h.embedGraspOrigin(c),
	})
}

func (h *Handlers) issueEmbedTicket(c *gin.Context, claims shareapi.EmbedClaims) {
	ticket, exp, err := h.Embed.IssueTicket(c.Request.Context(), claims)
	if err != nil {
		writeError(c, errEmbedTicketFailed)
		return
	}
	c.JSON(http.StatusOK, embedTicketResponse{Ticket: ticket, RunID: claims.RunID, NodeID: claims.NodeID, ExpiresAt: exp})
}

// PublicEmbedTicket mints a drawer ticket for a review share link.
// POST /public/approvals/embed-ticket (share token in X-Gate-Share-Token)
func (h *Handlers) PublicEmbedTicket(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketTicket) {
		return
	}
	if h.ShareApprovals == nil || h.Embed == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.EmbedUnavailable, "The embedded preview service is unavailable", nil), "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	// Share tokens only: a drawer token must not mint further credentials.
	if token == "" || !gateshare.ValidTokenShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.ShareApprovals.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st == shareapi.StateNone {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	if st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	if lookup.Kind != shareapi.KindReview || lookup.Node == nil || !models.PreviewCapableNode(lookup.Node.Caps) {
		writePublicError(c, apperr.New(http.StatusForbidden, apperr.ShareChatUnsupported, "this share link does not support preview page chat", nil), nil)
		return
	}
	if !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionReply) {
		writePublicError(c, errPublicReplyDenied, nil)
		return
	}
	lane, ok := h.requestLane(c, token, lookup)
	if !ok {
		return
	}
	runID, nodeID := lookup.Link.RunID, lookup.Link.NodeID
	if h.directPreviewOrigin(runID, nodeID) == "" {
		writeError(c, errDirectPreviewUnavailable)
		return
	}
	ticket, exp, err := h.Embed.IssueTicket(c.Request.Context(), shareapi.EmbedClaims{
		Kind:           shareapi.EmbedShare,
		RunID:          runID,
		NodeID:         nodeID,
		ShareTokenHash: lookup.Link.TokenHash,
		Lane:           lane,
		GraspOrigin:    h.embedGraspOrigin(c),
	})
	if err != nil {
		writeError(c, errEmbedTicketFailed)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":    shareapi.StateActive,
		"ticket":    ticket,
		"runId":     runID,
		"nodeId":    nodeID,
		"expiresAt": exp,
	})
}

// sameOriginRequest reports whether the browser says this request came from a
// page on this host. Origin is required; there is no Referer fallback.
func sameOriginRequest(c *gin.Context) bool {
	u, err := url.Parse(strings.TrimSpace(c.GetHeader("Origin")))
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, strings.TrimSpace(c.Request.Host))
}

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
	claims, token, exp, err := h.Embed.ExchangeTicket(c.Request.Context(), body.Ticket)
	if errors.Is(err, share.ErrEmbedTicketSpent) {
		writeLegacyError(c, apperr.New(http.StatusUnauthorized, apperr.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil), "invalid_ticket", nil)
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
	ancestors := "'none'"
	if origin := h.directPreviewOrigin(c.Param("runId"), c.Param("nodeId")); origin != "" {
		ancestors = origin
		// The launcher substitutes the Grasp hostname when a preview port is
		// published on loopback and Grasp is reached from another machine.
		page, _ := url.Parse("http://" + c.Request.Host)
		u, _ := url.Parse(origin)
		if page != nil && page.Hostname() != "" && !loopbackPreviewHost(page.Hostname()) && loopbackPreviewHost(u.Hostname()) {
			host := page.Hostname()
			if port := u.Port(); port != "" {
				host = net.JoinHostPort(host, port)
			} else if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			ancestors += " " + u.Scheme + "://" + host
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "frame-ancestors "+ancestors)
	b, err := os.ReadFile("./web/dist/index.html")
	if err != nil {
		c.String(http.StatusOK, "<!doctype html><html><head><meta charset=\"utf-8\"><title>Grasp</title></head><body></body></html>")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}

func loopbackPreviewHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

// MCPEmbedOrigin lets the sandbox learn which Grasp origin serves the drawer
// for a ticket, without consuming it.
// GET /mcp/runs/:runId/embed-origin?ticket=&nodeId=
func (h *Handlers) MCPEmbedOrigin(c *gin.Context) {
	runID := c.Param("runId")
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
	h.writeEmbedTicketOrigin(c, c.Param("runId"), nodeID)
}

func (h *Handlers) writeEmbedTicketOrigin(c *gin.Context, runID, nodeID string) {
	if h.Embed == nil {
		writeError(c, errEmbedUnavailable)
		return
	}
	claims, ok := h.Embed.PeekTicket(c.Request.Context(), c.Query("ticket"))
	if !ok || claims.RunID != runID {
		writeLegacyError(c, errEmbedTicketInvalid, "invalid_ticket", nil)
		return
	}
	if nodeID != "" && nodeID != claims.NodeID {
		writeLegacyError(c, errEmbedTicketInvalid, "invalid_ticket", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"origin": claims.GraspOrigin,
		"runId":  claims.RunID,
		"nodeId": claims.NodeID,
		"kind":   claims.Kind,
	})
}
