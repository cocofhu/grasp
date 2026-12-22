package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func (h *Handlers) InstallationMaintenance(c *gin.Context) {
	if h.Auth != nil {
		s, ok := auth.GetSession(c)
		if !ok || !h.Auth.IsAdmin(c.Request.Context(), s.Username) {
			writeError(c, apperr.New(http.StatusForbidden, apperr.AdminRequired, "administrator required", nil))
			return
		}
	}
	if h.Maintenance == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.MaintenanceUnavailable, "maintenance unavailable", nil))
		return
	}
	status, err := h.Maintenance(c.Request.Context(), c.Request.Method == http.MethodPost)
	if err != nil {
		_ = c.Error(err)
		writeCodedError(c, apperr.New(http.StatusConflict, apperr.MaintenanceConflict, "installation maintenance is blocked", nil), gin.H{"status": status})
		return
	}
	c.JSON(http.StatusOK, status)
}
