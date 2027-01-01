package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

const opaqueOriginNull = "null"

// previewSession resolves the current actor before exposing chat metadata.
func (h *Handlers) previewSession(c *gin.Context) bool {
	user, ok := h.conversationReady(c)
	if !ok {
		return false
	}
	if _, err := h.Conversation.SessionRecord(c.Param("id"), user); err != nil {
		writeError(c, err)
		return false
	}
	return true
}

func (h *Handlers) GetSessionPreview(c *gin.Context) {
	if h.previewSession(c) {
		if message.IsProjectChat(c.Param("id")) {
			c.Header("Cache-Control", "private, no-store")
		}
		c.JSON(http.StatusOK, gin.H{"preview": h.activePreview(c.Request.Context(), c.Param("id"))})
	}
}

// activePreview is the JSON value of a session's active preview: nil when none.
func (h *Handlers) activePreview(ctx context.Context, sessionID string) *previewtypes.PreviewPort {
	if h.Preview == nil {
		return nil
	}
	p, err := h.Preview.ActivePreview(sessionID)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(sessionID)).Msg("load active preview failed")
		return nil
	}
	return p
}

// Root-absolute attribute references (src/href/action/...) that must be
// re-anchored under the preview sub-path. RE2 has no backreferences, so double-
// and single-quoted attributes are handled by two patterns. `//host` protocol-
// relative and `/x` root-absolute are distinguished by requiring the char after
// the leading slash to not be another slash (or quote).
var (
	reRootAbsDbl = regexp.MustCompile(`(\s(?:src|href|action|poster|data-src)=")/([^/"][^"]*|)"`)
	reRootAbsSgl = regexp.MustCompile(`(\s(?:src|href|action|poster|data-src)=')/([^/'][^']*|)'`)
	reHeadOpen   = regexp.MustCompile(`(?i)<head[^>]*>`)
	reHtmlOpen   = regexp.MustCompile(`(?i)<html[^>]*>`)
	reHasBase    = regexp.MustCompile(`(?i)<base\s`)
)

// PreviewProxy reverse-proxies /preview/:sessionId/:port/* to the sandbox
// app, transparently (like nginx proxy_pass + sub_filter): it strips the mount
// prefix so the app is dialed at its own root, then rewrites HTML responses so
// the browser re-anchors relative and root-absolute URLs under the sub-path.
// This lets the sandboxed app serve at "/" with zero path/base awareness — the
// Runtime reaches it at 127.0.0.1:<port> inside the sandbox.
//
// The registration selects the sandbox and port. A new request resolves the
// current launch even if the previous connection used the same port.
func (h *Handlers) PreviewProxy(c *gin.Context) {
	sessionID := c.Param("sessionId")

	port, err := strconv.Atoi(c.Param("port"))
	if err != nil || port <= 0 {
		c.String(http.StatusBadRequest, "bad port")
		return
	}
	writePreviewCORS(c)
	if c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != "" {
		c.Status(http.StatusNoContent)
		return
	}
	if h.Preview == nil {
		c.String(http.StatusServiceUnavailable, "preview unavailable")
		return
	}

	reg := h.lookupPreviewRegistration(c.Request.Context(), sessionID, port)
	shared := message.IsProjectChat(sessionID)
	if shared {
		cancel, allowed := h.authorizeProjectPreview(c, reg)
		if !allowed {
			if !c.IsAborted() {
				projectAbsent(c)
			}
			return
		}
		defer cancel()
		c.Header("Cache-Control", "private, no-store")
		c.Header("Referrer-Policy", "no-referrer")
	}
	app, ok := h.livePreviewUpstream(c, reg)
	if !ok {
		return
	}
	target := app.Target()
	prefix, ok := h.Preview.StripPreviewMount(c.Request.URL, sessionID, port)
	if !ok {
		c.String(http.StatusBadRequest, "bad preview path")
		return
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = app
	proxy.FlushInterval = 100 * time.Millisecond
	rewritePreview := h.previewRewriter(prefix)
	proxy.ModifyResponse = func(resp *http.Response) error {
		stripPrivateReservedHeaders(resp.Header)
		dropSessionSetCookie(resp.Header)
		if shared {
			resp.Header.Del("Cache-Control")
			resp.Header.Del("Referrer-Policy")
		}
		resp.Header.Del("Access-Control-Allow-Origin")
		resp.Header.Del("Access-Control-Allow-Credentials")
		// App code must never run with the Grasp origin, even as a top-level tab.
		// allow-popups-to-escape-sandbox and allow-same-origin would undo that.
		resp.Header.Add("Content-Security-Policy", previewSandboxCSP)
		return rewritePreview(resp)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Ctx(c.Request.Context()).Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(sessionID)).Int("port", port).
			Msg("preview upstream unreachable")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("preview upstream unreachable"))
	}

	forwardCookiesToUpstream(c.Request)
	servePreviewUpstream(c, proxy, target, prefix)
}

// livePreviewUpstream verifies the project binding, wakes a paused sandbox,
// records activity and binds the request to the current launch.
func (h *Handlers) livePreviewUpstream(c *gin.Context, reg previewtypes.PreviewPort) (previewapi.Upstream, bool) {
	sandboxName := reg.SandboxName
	if sandboxName == "" {
		c.String(http.StatusNotFound, "preview not registered")
		return nil, false
	}
	if !h.privatePreviewBound(reg) {
		c.String(http.StatusGone, "preview expired")
		return nil, false
	}
	if h.Sbx == nil || h.Sbx.Manager() == nil || h.Preview == nil {
		c.String(http.StatusServiceUnavailable, "preview unavailable")
		return nil, false
	}
	if reg.Kind != previewtypes.PreviewPortKindPort || reg.URL != "" || reg.RegistrationID == 0 {
		c.String(http.StatusNotFound, "preview not registered")
		return nil, false
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	if h.Sbx.Manager().Status(ctx, sandboxName) != string(sandboxstate.SandboxObservationRunning) {
		cancel()
		// Restoration can exceed the short upstream health-probe budget.
		if err := h.Sbx.EnsureRunningByName(c.Request.Context(), sandboxName); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, sandboxapi.ErrConversationSandboxGone) {
				c.String(http.StatusGone, "sandbox recycled")
				return nil, false
			}
			c.String(http.StatusConflict, "sandbox recovery unavailable: %v", err)
			return nil, false
		}
		ctx, cancel = context.WithTimeout(c.Request.Context(), 5*time.Second)
	}
	defer cancel()
	h.Sbx.TouchActivityByName(sandboxName)
	return h.probePreview(ctx, c, reg)
}

// The upstream belongs to this controller and is valid only for this request.
func (h *Handlers) probePreview(ctx context.Context, c *gin.Context, reg previewtypes.PreviewPort) (previewapi.Upstream, bool) {
	app, healthy := h.Preview.ProbeRegisteredPort(ctx, reg)
	if !healthy {
		c.String(http.StatusServiceUnavailable, "preview service unavailable")
		return nil, false
	}
	return app, true
}

// servePreviewUpstream forwards the app path with its public mount headers.
func servePreviewUpstream(c *gin.Context, proxy *httputil.ReverseProxy, target *url.URL, prefix string) {
	// Ask upstream for identity encoding so ModifyResponse can rewrite HTML
	// bodies (a gzipped body can't be sub_filtered without decoding first).
	c.Request.Header.Set("Accept-Encoding", "identity")

	publicHost := c.Request.Host
	if fh := c.GetHeader("X-Forwarded-Host"); fh != "" {
		publicHost = fh
	}
	c.Request.Header.Set("X-Forwarded-Host", publicHost)
	c.Request.Header.Set("X-Forwarded-Prefix", strings.TrimRight(prefix, "/"))
	proto := c.GetHeader("X-Forwarded-Proto")
	if proto == "" {
		if c.Request.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	c.Request.Header.Set("X-Forwarded-Proto", proto)
	c.Request.Host = target.Host
	if c.Request.Header.Get("Origin") != "" {
		c.Request.Header.Set("Origin", target.Scheme+"://"+target.Host)
	}
	c.Request.Header.Del("Forwarded")
	stripPrivateReservedHeaders(c.Request.Header)
	proxy.ServeHTTP(c.Writer, c.Request)
}

// rewritePreviewResponse re-anchors upstream responses under the preview sub-path
// so the sandboxed app needs no base/path awareness:
//   - 3xx Location headers pointing at a root-absolute path get the prefix
//     prepended (this is what kills the redirect loop when the app redirects "/").
//   - HTML bodies get root-absolute src/href/action attributes rewritten.
//     Preserve the document URL as the base for nested paths and queries.
//
// JS/CSS bodies are intentionally left untouched to avoid corrupting bundles;
// once the entry HTML points at the right asset URLs, Vite/webpack chunks load
// relative to their own module URL and resolve correctly.
// Optional headHTML precedes the app scripts in HTML documents.
func rewritePreviewResponse(prefix, headHTML string) func(*http.Response) error {
	return func(resp *http.Response) error {
		// Never touch a protocol switch (WebSocket/HMR upgrade).
		if resp.StatusCode == http.StatusSwitchingProtocols {
			return nil
		}

		// Re-anchor redirects to a root-absolute path.
		if loc := resp.Header.Get("Location"); loc != "" {
			if isRootAbsolute(loc) {
				resp.Header.Set("Location", prefix+strings.TrimPrefix(loc, "/"))
			}
		}

		if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
			return nil
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()

		html := string(body)
		// Rewrite root-absolute attribute URLs BEFORE injecting our own <base>
		// (whose href starts with the prefix and would otherwise be double-prefixed).
		dblRepl := "${1}" + prefix + "${2}\""
		sglRepl := "${1}" + prefix + "${2}'"
		html = reRootAbsDbl.ReplaceAllString(html, dblRepl)
		html = reRootAbsSgl.ReplaceAllString(html, sglRepl)

		head := headHTML
		if strings.HasPrefix(prefix, "/preview/"+message.ProjectIDPrefix) {
			html = projectAssetHTML(html, prefix)
			head += projectFetchShim
		}
		if (resp.Request == nil || resp.Request.URL.RequestURI() == "/") && !reHasBase.MatchString(html) {
			head = `<base href="` + prefix + `">` + head
		}
		if head != "" {
			if loc := reHeadOpen.FindStringIndex(html); loc != nil {
				html = html[:loc[1]] + head + html[loc[1]:]
			} else if loc := reHtmlOpen.FindStringIndex(html); loc != nil {
				html = html[:loc[1]] + head + html[loc[1]:]
			} else {
				html = head + html
			}
		}

		newBody := []byte(html)
		resp.Body = io.NopCloser(bytes.NewReader(newBody))
		resp.ContentLength = int64(len(newBody))
		resp.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
		resp.Header.Del("Content-Encoding")
		return nil
	}
}

const previewSandboxCSP = "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads"

// previewStorageShim keeps apps that touch Web Storage or document.cookie at
// startup working in the opaque origin, where those APIs throw. Values live
// for the page only.
const previewStorageShim = `<script>(function(){` +
	`function mem(){var d={};return{get length(){return Object.keys(d).length},` +
	`key:function(i){var k=Object.keys(d);return i<k.length?k[i]:null},` +
	`getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(d,k)?d[k]:null},` +
	`setItem:function(k,v){d[String(k)]=String(v)},removeItem:function(k){delete d[String(k)]},clear:function(){d={}}}}` +
	`["localStorage","sessionStorage"].forEach(function(n){try{window[n]}catch(e){` +
	`try{Object.defineProperty(window,n,{value:mem(),configurable:true})}catch(_){}}});` +
	`try{document.cookie}catch(e){var j={};try{Object.defineProperty(document,"cookie",{configurable:true,` +
	`get:function(){return Object.keys(j).map(function(k){return k+"="+j[k]}).join("; ")},` +
	`set:function(v){v=String(v);var p=v.split(";")[0],i=p.indexOf("=");if(i<1)return;var k=p.slice(0,i).trim();` +
	`if(/;\s*max-age=(0|-)|;\s*expires=thu, 01 jan 1970/i.test(v))delete j[k];else j[k]=p.slice(i+1).trim()}})}catch(_){}}` +
	`})()</script>`

// writePreviewCORS answers for the opaque origin the sandboxed preview runs
// in: the app's requests to its own paths arrive with Origin: null.
func writePreviewCORS(c *gin.Context) {
	header := c.Writer.Header()
	if c.GetHeader("Origin") == opaqueOriginNull {
		header.Set("Access-Control-Allow-Origin", "null")
		header.Set("Access-Control-Allow-Credentials", "true")
		header.Add("Vary", "Origin")
	} else {
		header.Set("Access-Control-Allow-Origin", "*")
	}
	header.Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
	allowed := c.GetHeader("Access-Control-Request-Headers")
	if allowed == "" {
		allowed = "Content-Type, Authorization"
	}
	header.Set("Access-Control-Allow-Headers", allowed)
}

func reservedPreviewCookie(name string) bool {
	return name == auth.CookieName || name == projectPreviewCookie
}

// dropSessionSetCookie keeps the app's cookies but never lets it set
// cf_session, which would share this host with the workspace.
func dropSessionSetCookie(header http.Header) {
	values := header.Values("Set-Cookie")
	header.Del("Set-Cookie")
	for _, v := range values {
		name, _, _ := strings.Cut(v, "=")
		if !reservedPreviewCookie(strings.TrimSpace(name)) {
			header.Add("Set-Cookie", v)
		}
	}
}

// isRootAbsolute reports whether p is a root-absolute path ("/x") rather than a
// protocol-relative ("//host") or absolute ("http://") URL.
func isRootAbsolute(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//")
}

// Only an active registration can select a port. Never infer one from the
// conversation's sandbox or combine fields from different registrations.
func (h *Handlers) lookupPreviewRegistration(ctx context.Context, sessionID string, port int) previewtypes.PreviewPort {
	if active := h.activePreview(ctx, sessionID); active != nil && active.SessionID == sessionID && active.Port == port {
		return *active
	}
	return previewtypes.PreviewPort{}
}
