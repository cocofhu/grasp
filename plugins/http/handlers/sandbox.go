package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	httpmsg "github.com/cocofhu/grasp/plugins/http/messages"
	"github.com/cocofhu/grasp/plugins/http/mount"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

var errSandboxIDInvalid = apperr.New(http.StatusBadRequest, sandboxcodes.SandboxIDInvalid, "bad id", nil)

func parseUintParam(c *gin.Context, name string) (uint, bool) {
	// bitSize=strconv.IntSize rejects values that cannot fit platform uint (CodeQL #10).
	v, err := strconv.ParseUint(c.Param(name), 10, strconv.IntSize)
	if err != nil {
		return 0, false
	}
	return uint(v), true
}

// SandboxLog returns a sandbox container's raw stdout/stderr (docker logs),
// preferring live output and falling back to the archived snapshot captured at
// teardown. Used for post-mortem troubleshooting (e.g. failed git clone).
// A missing source returns found=false. Upstream read failures return HTTP 502.
func (h *Handlers) SandboxLog(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	content, live, err := h.Sbx.SandboxLogByID(c.Request.Context(), id)
	if err != nil {
		writeSandboxLogErr(c, err)
		return
	}
	c.JSON(http.StatusOK, sandboxapi.LogView{Content: content, Live: live, Found: true})
}

func writeSandboxLogErr(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusOK, sandboxapi.LogView{})
		return
	}
	writeError(c, apperr.Wrap(err, http.StatusBadGateway, sandboxcodes.SandboxLogUnavailable, "sandbox log read failed", nil))
}

// GetSandbox returns one sandbox with live-derived status.
func (h *Handlers) GetSandbox(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	v, err := h.Sbx.GetView(c.Request.Context(), id)
	if err != nil {
		writeErrorStatus(c, http.StatusNotFound, err)
		return
	}
	c.JSON(http.StatusOK, v.PublicView())
}

// SetSandboxKeepAlive changes the idle policy without waking a saved project.
func (h *Handlers) SetSandboxKeepAlive(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	var body struct {
		KeepAlive *bool `json:"keepAlive"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.KeepAlive == nil {
		writeError(c, apperr.New(http.StatusBadRequest, sandboxcodes.KeepAliveRequired, "keepAlive (boolean) is required", nil))
		return
	}
	if err := h.Sbx.SetKeepAlive(c.Request.Context(), id, *body.KeepAlive); err != nil {
		writeError(c, err)
		return
	}
	h.GetSandbox(c)
}

// WakeSandbox restores the shared project environment independently of any chat.
func (h *Handlers) WakeSandbox(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	if err := h.Sbx.Wake(c.Request.Context(), id); err != nil {
		writeError(c, err)
		return
	}
	h.GetSandbox(c)
}

// SandboxCapacity reports the same global admission count used by create and resume.
func (h *Handlers) SandboxCapacity(c *gin.Context) {
	capacity, err := h.Sbx.Capacity()
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, sandboxcodes.SandboxCapacityUnavailable, "sandbox capacity unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, capacity)
}

func (h *Handlers) sandboxUser(c *gin.Context) (string, bool) {
	if session, ok := auth.GetSession(c); ok {
		return session.Username, true
	}
	return h.sessionUser(c)
}

// ListSandboxes returns the current user's interactive sandboxes.
func (h *Handlers) ListSandboxes(c *gin.Context) {
	user, ok := h.sandboxUser(c)
	if !ok {
		return
	}
	if project, scoped := c.GetQuery("projectId"); scoped {
		h.listShellTarget(c, user, project)
		return
	}
	views, err := h.Sbx.ListOwned(c.Request.Context(), user)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, views)
}

// StopSandbox saves a recovery point and releases runtime resources.
func (h *Handlers) StopSandbox(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	if err := h.Sbx.Stop(c.Request.Context(), id); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, sandboxapi.StopResult{Status: string(sandboxstate.SandboxStatusStopped)})
}

func (h *Handlers) CleanupSandboxes(c *gin.Context) {
	user, ok := h.sandboxUser(c)
	if !ok {
		return
	}
	result, err := h.Sbx.CleanupIdle(c.Request.Context(), user)
	if err != nil {
		writeError(c, apperr.Wrap(err, http.StatusServiceUnavailable, sandboxcodes.SandboxServiceUnavailable, "sandbox inventory unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, result)
}

// SandboxTerminal bridges a browser xterm to an interactive shell inside the
// sandbox container over WebSocket. Client frames: {"type":"input","data":"…"}
// and {"type":"resize","cols":N,"rows":M}. Server frames are raw PTY bytes.
func (h *Handlers) SandboxTerminal(c *gin.Context) {
	if h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		writeError(c, errSandboxIDInvalid)
		return
	}
	actor, ok := h.sandboxUser(c)
	if !ok {
		return
	}
	access, ok := h.terminalAccess(c, actor, id)
	if !ok {
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Ctx(c.Request.Context()).Debug().Uint64("sandbox_id", uint64(id)).Err(err).Msg("sandbox websocket upgrade failed")
		return
	}
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	term, release, err := h.Sbx.AcquireTerminal(ctx, id, access.owner, access.location, access.allocation)
	if err != nil {
		message := err.Error()
		if access.renew != nil {
			message = "project shell unavailable"
		}
		_ = conn.WriteJSON(gin.H{"type": "error", "data": message})
		return
	}
	if access.renew != nil {
		if !access.renew(ctx) {
			release()
			return
		}
		go h.renewTerminal(ctx, conn, access.renew)
	}
	h.Sbx.TouchActivity(id)
	done := make(chan struct{})
	go forwardTerminalOutput(conn, term, done)
	defer func() {
		_ = conn.Close()
		cancel()
		release()
		<-done
	}()
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if access.renew != nil && !access.renew(ctx) {
			return
		}
		if err := h.terminalInput(term, id, data); err != nil {
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "PTY input failed"), time.Now().Add(time.Second))
			return
		}
	}
}

func forwardTerminalOutput(conn *websocket.Conn, term io.Reader, done chan<- struct{}) {
	defer close(done)
	// A lost Runner or an exited shell must also wake the browser reader.
	defer func() { _ = conn.Close() }()
	buf := make([]byte, 4096)
	for {
		n, rerr := term.Read(buf)
		if n > 0 {
			if werr := conn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
				return
			}
		}
		if rerr != nil {
			_ = conn.WriteMessage(websocket.CloseMessage, nil)
			return
		}
	}
}

func (h *Handlers) terminalInput(term *gateway.SSHTerminal, id uint, data []byte) error {
	var m struct {
		Type terminalClientMessage `json:"type"`
		Data string                `json:"data"`
		Cols uint16                `json:"cols"`
		Rows uint16                `json:"rows"`
	}
	if json.Unmarshal(data, &m) != nil || m.Type == terminalClientMessageUnset {
		_, err := term.Write(data)
		return err
	}
	switch m.Type {
	case terminalClientMessageInput:
		h.Sbx.TouchActivity(id)
		_, err := io.WriteString(term, m.Data)
		return err
	case terminalClientMessageResize:
		return term.Resize(m.Rows, m.Cols)
	case terminalClientMessageUnset:
	}
	return nil
}

// SandboxProxy signs in and serves the IDE on streams for one launch.
func (h *Handlers) SandboxProxy(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		c.String(http.StatusBadRequest, "bad id")
		return
	}
	user, ok := h.sandboxUser(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	dial, password, err := h.Sbx.IDEUpstream(ctx, id, user)
	if err != nil || dial == nil {
		c.String(http.StatusNotFound, "no code-server for this sandbox")
		return
	}
	h.serveSandboxIDE(c, id, dial, password)
}

// The authority exists only for HTTP Host and Origin. A request has no
// shared connection cache, environment proxy or DNS path to another guest.
const ideHost = "ide.invalid"
const ideNetwork = "tcp"

func ideTransport(parent context.Context, dial gateway.IDEDialer) *http.Transport {
	return &http.Transport{
		DisableKeepAlives:     true,
		ExpectContinueTimeout: time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if network != ideNetwork || addr != ideHost+":80" {
				return nil, errors.New("invalid IDE authority")
			}
			// net/http may detach a dial from request cancellation.
			// The pool bounds upgrades, including a cold code-server launch.
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(parent, cancel)
			defer stop()
			return dial(ctx)
		},
	}
}

// serveSandboxIDE mounts code-server at the project's IDE path.
func (h *Handlers) serveSandboxIDE(c *gin.Context, sandboxID uint, dial gateway.IDEDialer, password string) {
	h.Sbx.TouchActivity(sandboxID)
	mountPrefix := sandboxMountPrefix(sandboxID)
	if strings.TrimSpace(password) != "" {
		if isWebSocketUpgrade(c.Request) {
			cookies, loginErr := forceUpstreamLogin(c.Request.Context(), dial, password)
			if loginErr != nil {
				log.Ctx(c.Request.Context()).Warn().Err(loginErr).Uint("sandboxId", sandboxID).
					Msg("code-server WS force login failed")
			} else {
				applyUpstreamLoginCookies(c, sandboxMountPrefix(sandboxID), cookies)
			}
		} else if err := autoLoginCodeServer(c, sandboxID, dial, password); err != nil {
			log.Ctx(c.Request.Context()).Warn().Err(err).Uint("sandboxId", sandboxID).
				Msg("code-server auto login failed")
		}
	}

	target := &url.URL{Scheme: "http", Host: ideHost}
	// Go 1.26 deprecates ReverseProxy.Director (staticcheck SA1019). Rewrite
	// is the supported hook. Match NewSingleHostReverseProxy: rewrite the
	// URL, keep the Host the caller already set to the upstream, and still
	// append X-Forwarded-For. Do not set X-Forwarded-Host; code-server
	// prefers that header over Host.
	proxy := &httputil.ReverseProxy{
		FlushInterval: 100 * time.Millisecond,
		Transport:     ideTransport(c.Request.Context(), dial),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Ctx(c.Request.Context()).Warn().Err(err).Uint("sandboxId", sandboxID).Str("channel", "IDE").
				Msg("sandbox upstream unreachable")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(sandboxProxyErrorHTML(i18n.FromAcceptLanguage(r.Header.Get("Accept-Language")), "IDE", ideHost, err)))
		},
	}

	clientQ := url.Values{}
	for k, vv := range c.Request.URL.Query() {
		clientQ[k] = append([]string(nil), vv...)
	}
	proxy.Rewrite = func(pr *httputil.ProxyRequest) {
		host := pr.Out.Host
		pr.SetURL(target)
		pr.Out.Host = host
		mergeUpstreamQuery(pr.Out, clientQ)
		forwardCookiesToUpstream(pr.Out)
		if ip, _, splitErr := net.SplitHostPort(pr.In.RemoteAddr); splitErr == nil {
			if prior := pr.In.Header.Values("X-Forwarded-For"); len(prior) > 0 {
				ip = strings.Join(prior, ", ") + ", " + ip
			}
			pr.Out.Header.Set("X-Forwarded-For", ip)
		}
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("X-Frame-Options")
		rewriteUpstreamSetCookiePaths(resp, mountPrefix)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			rewriteRedirectLocation(resp, mountPrefix)
		}
		return nil
	}

	// Strip the IDE mount before forwarding.
	path := c.Param("path")
	if path == "" {
		path = "/"
	}
	c.Request.URL.Path = path
	c.Request.Host = target.Host
	// code-server enforces same-origin on WebSocket upgrades. Behind
	// this reverse proxy the browser Origin is the app host; rewrite it to the
	// upstream so the check passes.
	if c.Request.Header.Get("Origin") != "" {
		c.Request.Header.Set("Origin", target.Scheme+"://"+target.Host)
	}
	// code-server's host check prefers Forwarded / X-Forwarded-Host over Host.
	// Strip ingress-injected values so the rewritten Host wins.
	c.Request.Header.Del("Forwarded")
	c.Request.Header.Del("X-Forwarded-Host")
	proxy.ServeHTTP(c.Writer, c.Request)
}

// sandboxProxyErrorHTML renders a console-dark friendly iframe error page that
// identifies the upstream service without leaking auth tokens.
func sandboxProxyErrorHTML(l i18n.Tag, channel, dialAddr string, err error) string {
	reason := "connection failed"
	if err != nil {
		reason = err.Error()
	}
	// Arguments are escaped; the catalog text is trusted markup.
	args := i18n.Args{"Channel": html.EscapeString(channel), "Addr": html.EscapeString(dialAddr)}
	text := func(key i18n.Key) string { return i18n.Text(l, key, args) }
	why := html.EscapeString(reason)
	return `<!DOCTYPE html><html lang="` + string(l) + `"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<title>` + text(httpmsg.PageProxyUnreachableTitle) + `</title>` +
		`<style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
background:#0f1419;color:#e7ecf3;font:14px/1.55 ui-sans-serif,system-ui,sans-serif}
.card{max-width:36rem;padding:1.5rem 1.75rem}
h1{font-size:1.05rem;font-weight:600;margin:0 0 .6rem;color:#f3f6fb}
code{background:#1a2332;color:#9ecbff;padding:.12rem .4rem;border-radius:4px;font-size:12px}
.muted{color:#8b9bb4;margin-top:.85rem;font-size:12px;word-break:break-word}
</style></head><body><div class="card">` +
		`<h1>` + text(httpmsg.PageProxyUnreachableHeading) + `</h1>` +
		`<p>` + text(httpmsg.PageProxyUnreachableBody) + `</p>` +
		`<p class="muted">` + why + `</p>` +
		`</div></body></html>`
}

// ProjectSandboxAccess binds interactive and proxy requests to the same
// account check as chat, including upgrades outside the normal API group.
func (h *Handlers) ProjectSandboxAccess(c *gin.Context) {
	if _, bound := auth.GetSession(c); !bound && h.Auth != nil {
		if _, ok := h.Auth.RequireSession(c); !ok {
			c.Abort()
			return
		}
	}
	user, ok := h.sandboxUser(c)
	if !ok {
		c.Abort()
		return
	}
	param := "id"
	if c.Param("sandboxId") != "" {
		param = "sandboxId"
	}
	id, ok := parseUintParam(c, param)
	if !ok {
		writeError(c, errSandboxIDInvalid)
		c.Abort()
		return
	}
	if _, err := h.Sbx.ConnectionRecord(c.Request.Context(), id, user); err != nil {
		writeError(c, apperr.New(http.StatusNotFound, sandboxcodes.SandboxNotFound, "sandbox not found", map[string]any{"sandbox": id}))
		c.Abort()
	}
}

// SandboxAccess keeps the same session checks on API and WebSocket routes.
func (h *Handlers) SandboxAccess() mount.SandboxAccess {
	return mount.SandboxAccess{
		Sbx: h.Sbx, User: h.sandboxUser, Username: sessionUsername, ParseUintParam: parseUintParam,
		WriteError: writeError, InvalidBody: errInvalidRequestBody, InvalidID: errSandboxIDInvalid,
		RequireSession: func(c *gin.Context) bool {
			if h.Auth == nil {
				return true
			}
			_, ok := h.Auth.RequireSession(c)
			return ok
		},
	}
}
