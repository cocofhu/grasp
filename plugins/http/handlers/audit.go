package handlers

import (
	"strings"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	audithttp "github.com/cocofhu/grasp/plugins/identity/audit/httpapi"
)

// AuditRouteConfig shares installation access, attribution, and pagination with the audit routes.
func (h *Handlers) AuditRouteConfig() audithttp.Config {
	return audithttp.Config{
		Service:    func() auditapi.Service { return h.Audit },
		CanView:    h.canViewAudit,
		Actor:      h.auditActorFromContext,
		Page:       parsePage,
		Envelope:   paginatedResponse,
		WriteError: writeError,
	}
}

// auditActorFromContext returns the Session username or system+unattributable.
func (h *Handlers) auditActorFromContext(c *gin.Context) auditapi.Actor {
	if h.Auth == nil {
		return auditapi.SystemActor()
	}
	sess, ok := auth.GetSession(c)
	if !ok || sess == nil || strings.TrimSpace(sess.Username) == "" {
		return auditapi.SystemActor()
	}
	return auditapi.ActorFromUsername(sess.Username)
}

// Audit reads follow installation updates: the authenticated session is sufficient
// unless the host supplies a more restrictive policy.
func (h *Handlers) canViewAudit(c *gin.Context) bool {
	if h.CanViewAudit != nil {
		username := ""
		if sess, ok := auth.GetSession(c); ok {
			username = sess.Username
		}
		return h.CanViewAudit(username)
	}
	if h.Auth == nil {
		return true
	}
	_, ok := auth.GetSession(c)
	return ok
}

// recordAudit is a nil-safe helper for write-path instrumentation.
func (h *Handlers) recordAudit(rec auditapi.Record) {
	if h == nil || h.Audit == nil {
		return
	}
	h.Audit.Record(rec)
}
