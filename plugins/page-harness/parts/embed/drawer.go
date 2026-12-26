// Package embed installs the preview drawer only in products with a Web shell.
package embed

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
	"github.com/cocofhu/grasp/plugins/http/mount"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	"github.com/cocofhu/grasp/plugins/page-harness/embed"
	"github.com/cocofhu/grasp/plugins/page-harness/embed/api"
)

type Inputs struct {
	DB *gorm.DB
}

func Install(in Inputs) ([]mount.DrawerFactory, error) {
	return []mount.DrawerFactory{func(host mount.DrawerHost) mount.Drawer {
		return &drawer{host: host, store: embed.NewStore(in.DB)}
	}}, nil
}

type drawer struct {
	host  mount.DrawerHost
	store *embed.Store
}

var errSession = apperr.New(http.StatusUnauthorized, identitycodes.EmbedSessionInvalid, "The embedded session has expired or is invalid. Reopen the preview", nil)

// Issue binds a short-lived ticket to the signed-in owner and active preview.
func (d *drawer) Issue(c *gin.Context) {
	sessionID, user, ok := d.host.OwnedSession(c)
	if !ok {
		return
	}
	if _, active := d.host.PreviewSession(sessionID, user); !active || d.host.DirectOrigin(sessionID) == "" {
		d.host.WriteError(c, apperr.New(http.StatusConflict, agentloopcodes.DirectPreviewUnavailable, "no active direct preview", nil))
		return
	}
	ticket, expiry, err := d.store.IssueTicket(c.Request.Context(), api.EmbedClaims{
		Kind: api.EmbedConversation, SessionID: sessionID, Username: user, GraspOrigin: platformOrigin(c),
	})
	if err != nil {
		d.host.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ticket": ticket, "sessionId": sessionID, "expiresAt": expiry})
}

// Origin reveals the drawer origin without consuming the ticket.
func (d *drawer) Origin(c *gin.Context, sessionID string) {
	c.Header("Cache-Control", "no-store")
	claims, ok := d.store.PeekTicket(c.Request.Context(), c.Query("ticket"))
	if !ok || claims.SessionID != sessionID {
		d.host.WriteError(c, apperr.New(http.StatusNotFound, identitycodes.EmbedTicketInvalid, "The preview ticket is invalid or has expired. Reopen the preview", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"origin": claims.GraspOrigin, "sessionId": claims.SessionID, "kind": claims.Kind})
}

// Redeem requires a first-party request. A cross-site form cannot send the
// marker and the drawer endpoints never grant a cross-origin preflight.
func (d *drawer) Redeem(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if strings.TrimSpace(c.GetHeader("X-Grasp-Embed")) != "1" || !sameOrigin(c) {
		d.host.WriteError(c, apperr.New(http.StatusForbidden, identitycodes.CSRF, "request failed the security check", nil))
		return
	}
	var body struct {
		Ticket string `json:"ticket"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		d.host.WriteError(c, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid request body", nil))
		return
	}
	claims, token, expiry, err := d.store.ExchangeTicket(c.Request.Context(), body.Ticket)
	if err != nil {
		d.host.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "kind": claims.Kind, "sessionId": claims.SessionID, "expiresAt": expiry})
}

// Check the current sandbox on every request, even for unexpired sessions.
func (d *drawer) authorize(c *gin.Context, token string) (*api.EmbedClaims, uint) {
	c.Header("Cache-Control", "no-store")
	sessionID := c.Param("sessionId")
	claims, ok := d.store.LookupSession(c.Request.Context(), token)
	if ok && claims.SessionID == sessionID {
		if id, active := d.host.PreviewSession(sessionID, claims.Username); active {
			c.Set(mount.DrawerUserKey, claims.Username)
			c.Params = append(c.Params, gin.Param{Key: "id", Value: sessionID})
			return claims, id
		}
	}
	c.Abort()
	d.host.WriteError(c, errSession)
	return nil, 0
}

func (d *drawer) Authorize(c *gin.Context) {
	token := c.GetHeader("Authorization")
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = token[len("bearer "):]
	}
	if claims, _ := d.authorize(c, strings.TrimSpace(token)); claims != nil {
		c.Next()
	}
}

func (d *drawer) Chat(c *gin.Context) {
	// Browser sockets cannot send Authorization. Echo only the fixed name.
	const protocol = "grasp-conversation-embed"
	protocols := websocket.Subprotocols(c.Request)
	if !sameOrigin(c) || len(protocols) != 2 || protocols[0] != protocol {
		d.host.WriteError(c, errSession)
		return
	}
	if claims, sandboxID := d.authorize(c, protocols[1]); claims != nil {
		d.host.ServeChat(c, claims.Username, protocol, claims.ExpiresAt, sandboxID)
	}
}

func sameOrigin(c *gin.Context) bool {
	u, err := url.Parse(strings.TrimSpace(c.GetHeader("Origin")))
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, strings.TrimSpace(c.Request.Host))
}

func platformOrigin(c *gin.Context) string {
	const httpScheme, httpsScheme = "http", "https"
	u, err := url.Parse(strings.TrimSpace(c.GetHeader("Origin")))
	if err == nil && u.Host != "" && (u.Scheme == httpScheme || u.Scheme == httpsScheme) {
		return u.Scheme + "://" + u.Host
	}
	scheme := httpScheme
	if c.Request.TLS != nil {
		scheme = httpsScheme
	}
	if fwd := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))); fwd == httpScheme || fwd == httpsScheme {
		scheme = fwd
	}
	return scheme + "://" + c.Request.Host
}
