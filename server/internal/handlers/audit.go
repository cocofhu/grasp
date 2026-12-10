package handlers

import (
	"strings"

	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	audithttp "github.com/cocofhu/grasp/internal/audit/httpapi"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"

	"github.com/gin-gonic/gin"
)

// AuditRouteConfig shares workspace access, attribution, and pagination with the audit routes.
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
		return audit.SystemActor()
	}
	sess, ok := auth.GetSession(c)
	if !ok || sess == nil || strings.TrimSpace(sess.Username) == "" {
		return audit.SystemActor()
	}
	return audit.ActorFromUsername(sess.Username)
}

// canViewAudit reports whether the caller may list/export audit.
// Product rule: is_admin OR users who can manage workspace config (UpdateWorkspace).
// Today any authenticated user can UpdateWorkspace; tests may override via
// CanViewAudit to simulate a read-only denial.
func (h *Handlers) canViewAudit(c *gin.Context) bool {
	if h.CanViewAudit != nil {
		username := ""
		if sess, ok := auth.GetSession(c); ok && sess != nil {
			username = sess.Username
		}
		return h.CanViewAudit(username)
	}
	if h.Auth == nil {
		return true
	}
	sess, ok := auth.GetSession(c)
	if !ok || sess == nil {
		return false
	}
	if h.Auth.IsAdmin(c.Request.Context(), sess.Username) {
		return true
	}
	// Equivalent to "can UpdateWorkspace": any authenticated user today.
	return true
}

// recordAudit is a nil-safe helper for write-path instrumentation.
func (h *Handlers) recordAudit(rec auditapi.Record) {
	if h == nil || h.Audit == nil {
		return
	}
	h.Audit.Record(rec)
}
