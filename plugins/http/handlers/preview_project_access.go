package handlers

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
)

const (
	forwardedProtoHTTPS      = "https"
	projectPreviewCookie     = "__Secure-grasp_preview"
	fetchDestinationDocument = "document"
	fetchDestinationIFrame   = "iframe"
	fetchDestinationFrame    = "frame"
	fetchModeNavigation      = "navigate"
)

type previewAssetGrants interface {
	GrantPreviewAssets(context.Context, previewtypes.PreviewPort, string, time.Time) (string, error)
	PreviewAssetLogin(context.Context, previewtypes.PreviewPort, string) (string, error)
}

type previewLoginLookup interface {
	ActiveSession(context.Context, string) (*identityapi.Session, error)
}

// A project preview never accepts the chat ID as authority. A document load
// requires the main session. The sandboxed document has an opaque origin so
// only a short-lived HttpOnly cookie for this mount accompanies its assets.
func (h *Handlers) authorizeProjectPreview(c *gin.Context, reg previewtypes.PreviewPort) (context.CancelFunc, bool) {
	grants, ok := h.Preview.(previewAssetGrants)
	logins, canCheck := h.Auth.(previewLoginLookup)
	if !ok || !canCheck || h.Conversation == nil || !securePreviewHost(c.Request) || reg.RegistrationID == 0 {
		return nil, false
	}
	ctx := c.Request.Context()
	var login *identityapi.Session
	document := len(auth.SessionTokens(c)) != 0
	if document {
		var accepted bool
		if login, accepted = h.Auth.RequireSession(c); !accepted {
			return nil, false
		}
		ctx = c.Request.Context()
	} else {
		login = previewAssetActor(c, reg, grants, logins)
	}
	if login == nil || !h.projectPreviewVisible(ctx, reg, login.Username) {
		return nil, false
	}
	if document {
		until := time.Now().Add(5 * time.Minute)
		if login.ExpiresAt.Before(until) {
			until = login.ExpiresAt
		}
		token, err := grants.GrantPreviewAssets(ctx, reg, login.ID, until)
		if err != nil {
			return nil, false
		}
		http.SetCookie(c.Writer, &http.Cookie{
			Name: projectPreviewCookie, Value: token, Path: "/preview/" + url.PathEscape(reg.SessionID) + "/" + strconv.Itoa(reg.Port) + "/",
			HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode, Expires: until,
		})
	}
	ctx, cancel := context.WithCancel(ctx)
	c.Request = c.Request.WithContext(ctx)
	go h.watchPreview(ctx, cancel, logins, reg, *login)
	return cancel, true
}

func securePreviewHost(req *http.Request) bool {
	if req.TLS != nil || req.Header.Get("X-Forwarded-Proto") == forwardedProtoHTTPS {
		return true
	}
	host := (&url.URL{Host: req.Host}).Hostname()
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func previewAssetActor(c *gin.Context, reg previewtypes.PreviewPort, grants previewAssetGrants, logins previewLoginLookup) *identityapi.Session {
	dest := c.GetHeader("Sec-Fetch-Dest")
	if dest == "" || dest == fetchDestinationDocument || dest == fetchDestinationIFrame || dest == fetchDestinationFrame || c.GetHeader("Sec-Fetch-Mode") == fetchModeNavigation {
		return nil
	}
	if origin := c.GetHeader("Origin"); origin != "" && origin != opaqueOriginNull {
		return nil
	}
	cookies := c.Request.CookiesNamed(projectPreviewCookie)
	if len(cookies) != 1 {
		return nil
	}
	ctx := c.Request.Context()
	id, err := grants.PreviewAssetLogin(ctx, reg, cookies[0].Value)
	if err != nil {
		return nil
	}
	login, err := logins.ActiveSession(ctx, id)
	if err != nil {
		return nil
	}
	return login
}

func (h *Handlers) projectPreviewVisible(ctx context.Context, reg previewtypes.PreviewPort, actor string) bool {
	row, err := h.Conversation.SessionRecord(reg.SessionID, actor)
	if err != nil || row.ID != reg.SessionID {
		return false
	}
	owner, ok := h.sandboxExecutionOwner(ctx, actor, row.ProjectID)
	return ok && owner == row.UserID
}

// Long-lived responses, including HMR connections, must close on logout,
// role revocation or registration replacement on any control node.
func (h *Handlers) watchPreview(ctx context.Context, cancel context.CancelFunc, logins previewLoginLookup, reg previewtypes.PreviewPort, login identityapi.Session) {
	defer cancel()
	tick := h.tickers.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.Done():
			return
		case <-tick.C:
			current, err := logins.ActiveSession(ctx, login.ID)
			if err != nil || current == nil || current.Username != login.Username ||
				!h.projectPreviewVisible(ctx, reg, login.Username) ||
				h.lookupPreviewRegistration(ctx, reg.SessionID, reg.Port).RegistrationID != reg.RegistrationID {
				return
			}
		}
	}
}
