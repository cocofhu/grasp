package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

const (
	loopbackHostLocalhost = "localhost"
)

type publicPreviewTicketBody struct {
	Port    int    `json:"port"`
	Purpose string `json:"purpose"`
}

// PublicPreviewTicket exchanges a share token for a short-lived preview ticket.
// Share token stays in X-Gate-Share-Token; ticket may be used in WS query.
func (h *Handlers) PublicPreviewTicket(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketTicket) {
		return
	}
	if h.ShareApprovals == nil || h.GateShareTickets == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewTicketUnavailable, "Preview tickets are unavailable", nil), "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	if token == "" || !gateshare.ValidTokenShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	var body publicPreviewTicketBody
	if err := c.ShouldBindJSON(&body); err != nil || body.Port < 0 {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	purpose := shareapi.PreviewPurpose(strings.TrimSpace(body.Purpose))
	if purpose == shareapi.PurposeUnset {
		purpose = shareapi.PurposeVNC
	}
	// The remote desktop is the node's sandbox screen and needs no port; the
	// API proxy serves one registered port.
	if body.Port == 0 && purpose != shareapi.PurposeVNC {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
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
	if lookup.Kind != shareapi.KindReview || lookup.Node == nil || !lookup.Node.Caps.CanPreview() {
		writePublicError(c, apperr.New(http.StatusForbidden, apperr.SharePreviewUnsupported, "this share link does not support the remote preview", nil), nil)
		return
	}
	if body.Port > 0 {
		preview := h.publicAppPreview(lookup.Link.RunID, lookup.Link.NodeID)
		if preview == nil || preview.Port != body.Port {
			writePublicError(c, apperr.New(http.StatusNotFound, apperr.PortNotRegistered, "preview port is not registered", nil), nil)
			return
		}
		purpose = publicTicketPurpose(*preview, purpose)
	}
	ticket, exp, err := h.GateShareTickets.Issue(c.Request.Context(), lookup.Link.TokenHash, lookup.Link.RunID, lookup.Link.NodeID, body.Port, purpose)
	if err != nil {
		writeLegacyError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.PreviewTicketFailed, "The preview ticket could not be issued", nil), "unavailable", nil)
		return
	}
	out := gin.H{
		"status":    shareapi.StateActive,
		"ticket":    ticket,
		"expiresAt": exp,
		"port":      body.Port,
		"mode":      purpose,
	}
	if purpose == shareapi.PurposeVNC {
		out["wsPath"] = "/public/approvals/preview-vnc/ws"
	} else {
		out["iframePath"] = fmt.Sprintf("/public/approvals/preview-api/%s/", ticket)
	}
	c.JSON(http.StatusOK, out)
}

// publicTicketPurpose picks the ticket purpose for a registered port. External
// URLs only have the API proxy and plain ports only noVNC; IP-direct ports
// offer both, so the requested purpose wins.
func publicTicketPurpose(p gateshare.PublicPreview, requested shareapi.PreviewPurpose) shareapi.PreviewPurpose {
	if p.Kind == models.PreviewPortKindURL {
		return shareapi.PurposeAPI
	}
	if strings.TrimSpace(p.DirectURL) == "" {
		return shareapi.PurposeVNC
	}
	if requested == shareapi.PurposeAPI {
		return shareapi.PurposeAPI
	}
	return shareapi.PurposeVNC
}

// PublicPreviewVNC lets a share-ticket holder watch the node's sandbox
// desktop, the same screen signed-in viewers see (no Session).
func (h *Handlers) PublicPreviewVNC(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if h.ShareApprovals == nil || h.GateShareTickets == nil || h.Browser == nil || h.Preview == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.DesktopPreviewUnavailable, "vnc preview disabled", nil))
		return
	}
	ticket := strings.TrimSpace(c.Query("ticket"))
	claims, ok := h.GateShareTickets.Lookup(c.Request.Context(), ticket)
	if !ok || claims.Purpose != shareapi.PurposeVNC {
		writeError(c, apperr.New(http.StatusUnauthorized, apperr.PreviewTicketInvalid, "invalid ticket", nil))
		return
	}
	if !h.publicTicketLinkActive(c.Request.Context(), claims.TokenHash) {
		writeError(c, apperr.New(http.StatusForbidden, apperr.ShareLinkInactive, "share link inactive", nil))
		return
	}
	sandboxName, ok := h.Preview.SandboxForRunNode(claims.RunID, claims.NodeID)
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.PreviewSandboxGone, "sandbox not found", nil))
		return
	}
	sandboxIP, status, diagnostic := h.resolveDesktopSandbox(c.Request.Context(), sandboxName)
	if status != 0 {
		writeError(c, apperr.New(status, apperr.DesktopPreviewUnavailable, diagnostic, nil))
		return
	}
	h.serveDesktopVNC(c, sandboxName, sandboxIP, desktopVNCOptions{
		onConnected: func(conn *websocket.Conn, writeJSON func(any) error) func() {
			unregister := func() {}
			if h.GateShareSessions != nil {
				unregister = h.GateShareSessions.Register(claims.TokenHash, conn)
			}
			linkWatchDone := make(chan struct{})
			go h.watchPublicPreviewLink(claims.TokenHash, writeJSON, conn.Close, linkWatchDone)
			return func() {
				close(linkWatchDone)
				unregister()
			}
		},
		allowMsg: publicVncMsgAllowed,
	})
}

// publicVncMsgAllowed keeps anonymous viewers on in-sandbox loopback pages:
// the desktop shares the owner's browser profile, so a goto elsewhere would
// reach sites with the owner's logins.
func publicVncMsgAllowed(m vncClientMsg) bool {
	switch m.Type {
	case previewClientMessageClipboard, previewClientMessageClipboardWatch, previewClientMessageClipboardReset, previewClientMessageClipboardCheck:
		return false
	case previewClientMessageNavigate, previewClientMessageInspect:
	}
	if m.Type != previewClientMessageNavigate || (m.Action != previewNavigateActionGoto && m.Action != previewNavigateActionOpen && m.URL == "") {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(m.URL))
	if err != nil || (u.Scheme != httpSchemeHTTP && u.Scheme != httpSchemeHTTPS) {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "127.0.0.1", loopbackHostLocalhost, "::1":
		return true
	}
	return false
}

// PublicPreviewAPIProxy reverse-proxies API ports via opaque ticket path (leak-free).
// Must remain embeddable in same-origin public-page iframes (no DENY / frame-ancestors none).
func (h *Handlers) PublicPreviewAPIProxy(c *gin.Context) {
	applyPublicPreviewAPIHeaders(c)
	if h.ShareApprovals == nil || h.GateShareTickets == nil || h.MCP == nil || h.Preview == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.PreviewUnavailable, "preview unavailable", nil))
		return
	}
	ticket := strings.TrimSpace(c.Param("ticket"))
	claims, ok := h.GateShareTickets.Lookup(c.Request.Context(), ticket)
	if !ok || claims.Purpose != shareapi.PurposeAPI {
		writeError(c, apperr.New(http.StatusUnauthorized, apperr.PreviewTicketInvalid, "invalid ticket", nil))
		return
	}
	link := h.activePreviewLink(c.Request.Context(), claims.TokenHash)
	if link == nil {
		writeError(c, apperr.New(http.StatusForbidden, apperr.ShareLinkInactive, "share link inactive", nil))
		return
	}
	sharedApp := link.Kind == shareapi.KindAppPreview
	opaqueOrigin := c.GetHeader("Origin") == opaqueOriginNull
	if sharedApp {
		if active, _ := h.activeAppPreviewTicket(c.Request.Context(), claims); active == nil {
			writeError(c, apperr.New(http.StatusGone, apperr.ShareLinkInactive, "share link inactive", nil))
			return
		}
		path := c.Param("path")
		if path == "/__grasp" || strings.HasPrefix(path, "/__grasp/") {
			c.Status(http.StatusNoContent)
			return
		}
		if c.Request.Method == http.MethodOptions && opaqueOrigin {
			c.Header("Access-Control-Allow-Origin", "null")
			c.Header("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type")
			c.Status(http.StatusNoContent)
			return
		}
		proxyCtx, stopProxy := context.WithDeadline(c.Request.Context(), link.ExpiresAt)
		defer stopProxy()
		if websocket.IsWebSocketUpgrade(c.Request) || strings.Contains(c.GetHeader("Accept"), "text/event-stream") {
			go h.watchSharedAppProxy(proxyCtx, stopProxy, claims)
		}
		c.Request = c.Request.WithContext(proxyCtx)
	}

	runID, nodeID, port := claims.RunID, claims.NodeID, claims.Port
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	reg := h.lookupPreviewRegistration(runID, nodeID, port)
	host, sandboxName := reg.Host, reg.SandboxName
	private := h.previewProxyHardening()
	if private && !h.privatePreviewBound(reg) {
		writeError(c, apperr.New(http.StatusGone, apperr.PreviewExpired, "preview expired", nil))
		return
	}
	if h.Sbx != nil {
		if mgr := h.Sbx.Manager(); mgr != nil && sandboxName != "" {
			if mgr.Status(ctx, sandboxName) != string(models.SandboxObservationRunning) {
				writeError(c, apperr.New(http.StatusGone, apperr.PreviewSandboxGone, "sandbox recycled", nil))
				return
			}
			var ok bool
			if host, ok = h.refreshPreviewHost(ctx, c, reg); !ok {
				return
			}
		}
	}
	if host == "" {
		writeError(c, apperr.New(http.StatusNotFound, apperr.PreviewNotRegistered, "preview not registered", nil))
		return
	}
	target, err := url.Parse(host)
	if err != nil || target.Host == "" {
		writeError(c, apperr.New(http.StatusBadGateway, apperr.UpstreamUnavailable, "bad upstream host", nil))
		return
	}

	prefix := fmt.Sprintf("/public/approvals/preview-api/%s/", ticket)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = 100 * time.Millisecond
	proxy.ModifyResponse = publicPreviewAPIModifyResponse(prefix)
	if private {
		modify, upstreamPath := proxy.ModifyResponse, c.Param("path")
		proxy.ModifyResponse = func(resp *http.Response) error {
			if err := checkPrivateInjectorUpstream(reg, upstreamPath, resp); err != nil {
				return err
			}
			stripPrivateReservedHeaders(resp.Header)
			return modify(resp)
		}
	}
	if sharedApp {
		modify := proxy.ModifyResponse
		proxy.ModifyResponse = func(resp *http.Response) error {
			if err := modify(resp); err != nil {
				return err
			}
			// App code never runs with the Grasp origin, even if someone opens
			// the opaque iframe URL as a top-level tab.
			resp.Header.Add("Content-Security-Policy", "sandbox allow-scripts allow-forms")
			resp.Header.Del("Set-Cookie")
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Del("Access-Control-Allow-Credentials")
			if opaqueOrigin {
				resp.Header.Set("Access-Control-Allow-Origin", "null")
			}
			return nil
		}
		for _, header := range []string{"Cookie", "Authorization", "X-Gate-Share-Token", "X-Forwarded-Host", "Referer"} {
			c.Request.Header.Del(header)
		}
	}
	proxy.ErrorHandler = func(_ http.ResponseWriter, _ *http.Request, err error) {
		log.Warn().Err(err).Int("port", port).Msg("public preview-api upstream unreachable")
		writeError(c, apperr.New(http.StatusBadGateway, apperr.UpstreamUnavailable, "preview upstream unreachable", nil))
	}
	servePreviewUpstream(c, proxy, target, prefix, private)
}

func (h *Handlers) watchSharedAppProxy(ctx context.Context, stop context.CancelFunc, claims *shareapi.PreviewTicket) {
	defer stop()
	ticker := h.tickers.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.Done():
			return
		case <-ticker.C:
			if link, _ := h.activeAppPreviewTicket(ctx, claims); link == nil {
				return
			}
		}
	}
}

func (h *Handlers) publicAppPreview(runID, nodeID string) *gateshare.PublicPreview {
	if h.MCP == nil {
		return nil
	}
	p, ok := h.MCP.ActivePreview(runID, nodeID)
	if !ok || (p.Port <= 0 && strings.TrimSpace(p.URL) == "") {
		return nil
	}
	label := strings.TrimSpace(p.Label)
	out := &gateshare.PublicPreview{
		Port:      p.Port,
		Label:     label,
		Kind:      p.Kind,
		URL:       strings.TrimSpace(p.URL),
		Mode:      gateshare.InferPreviewMode(label),
		DirectURL: strings.TrimSpace(p.DirectURL),
	}
	if out.Kind == models.PreviewPortKindURL {
		out.DirectURL = out.URL
		out.Mode = string(gateshare.PublicPreviewModeURL)
	}
	return out
}

func (h *Handlers) publicTicketLinkActive(ctx context.Context, tokenHash string) bool {
	return h.activePreviewLink(ctx, tokenHash) != nil
}

func (h *Handlers) activePreviewLink(ctx context.Context, tokenHash string) *shareapi.Link {
	if h.ShareApprovals == nil || strings.TrimSpace(tokenHash) == "" {
		return nil
	}
	link, err := h.ShareApprovals.LoadLinkByTokenHash(ctx, tokenHash)
	if err != nil || link == nil || link.UsedAt != nil || link.RevokedAt != nil || !time.Now().Before(link.ExpiresAt) {
		return nil
	}
	return link
}

func (h *Handlers) watchPublicPreviewLink(
	tokenHash string,
	writeJSON func(any) error,
	closeFn func() error,
	done <-chan struct{},
) {
	ticker := h.tickers.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.Done():
			return
		case <-ticker.C:
			if h.publicTicketLinkActive(context.Background(), tokenHash) {
				continue
			}
			if writeJSON != nil {
				_ = writeJSON(gin.H{"type": "closed", "reason": "share_link_inactive"})
			}
			if closeFn != nil {
				_ = closeFn()
			}
			return
		}
	}
}

// applyPublicPreviewAPIHeaders sets cache/referrer/nosniff only and clears any
// framing deny headers that middleware may have applied. Unlike
// applyPublicSecurityHeaders, this path must remain embeddable same-origin.
func applyPublicPreviewAPIHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Writer.Header().Del("X-Frame-Options")
	c.Writer.Header().Del("Content-Security-Policy")
	c.Writer.Header().Del("Access-Control-Allow-Origin")
	c.Writer.Header().Del("Access-Control-Allow-Methods")
	c.Writer.Header().Del("Access-Control-Allow-Headers")
}

// publicPreviewAPIModifyResponse rewrites HTML under the opaque ticket prefix and
// strips upstream framing headers that would block same-origin iframe embedding.
func publicPreviewAPIModifyResponse(prefix string) func(*http.Response) error {
	inner := previewModifyResponse(prefix)
	return func(resp *http.Response) error {
		if err := inner(resp); err != nil {
			return err
		}
		resp.Header.Del("X-Frame-Options")
		csp := resp.Header.Get("Content-Security-Policy")
		cleaned := stripCSPDirective(csp, "frame-ancestors")
		if cleaned == "" {
			resp.Header.Set("Content-Security-Policy", "frame-ancestors 'self'")
		} else {
			resp.Header.Set("Content-Security-Policy", cleaned+"; frame-ancestors 'self'")
		}
		return nil
	}
}

func stripCSPDirective(csp, name string) string {
	parts := strings.Split(csp, ";")
	out := make([]string, 0, len(parts))
	prefix := strings.ToLower(strings.TrimSpace(name))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		lower := strings.ToLower(p)
		if lower == prefix || strings.HasPrefix(lower, prefix+" ") {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, "; ")
}
