package handlers

import (
	"strings"

	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gin-gonic/gin"
)

// DrawerRoutePrefix serves authenticated preview drawers without a public approval.
const DrawerRoutePrefix = "/embed-api/drawer"

func isDrawer(c *gin.Context) bool { return strings.HasPrefix(c.FullPath(), DrawerRoutePrefix+"/") }

// DrawerEvents opens the first-party event stream for a same-origin drawer.
func (h *Handlers) DrawerEvents(c *gin.Context) {
	if !sameOriginRequest(c) {
		applyPublicSecurityHeaders(c)
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	h.PublicGateEvents(c)
}

func (h *Handlers) approvalTransportAvailable(c *gin.Context) bool {
	if isDrawer(c) {
		return h.Embed != nil && h.DrawerReview != nil
	}
	return h.ShareApprovals != nil
}

func (h *Handlers) approvalLookup(c *gin.Context, token string) (*shareapi.Lookup, shareapi.LinkState, error) {
	if !isDrawer(c) {
		return h.ShareApprovals.LookupByToken(c.Request.Context(), token)
	}
	claims, ok := h.Embed.LookupSession(c.Request.Context(), token)
	if !ok || claims.Kind != shareapi.EmbedSession || claims.Username == "" {
		return nil, shareapi.StateNone, nil
	}
	return h.DrawerReview(c.Request.Context(), *claims)
}
