package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

func (h *Handlers) InstallationMaintenance(c *gin.Context) {
	if h.Auth != nil {
		s, ok := auth.GetSession(c)
		if !ok || !h.Auth.IsAdmin(c.Request.Context(), s.Username) {
			writeError(c, apperr.New(http.StatusForbidden, identitycodes.AdminRequired, "administrator required", nil))
			return
		}
	}
	if h.Maintenance == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, identitycodes.MaintenanceUnavailable, "maintenance unavailable", nil))
		return
	}
	status, err := h.Maintenance(c.Request.Context(), c.Request.Method == http.MethodPost)
	if err != nil {
		_ = c.Error(err)
		writeCodedError(c, apperr.New(http.StatusConflict, identitycodes.MaintenanceConflict, "installation maintenance is blocked", nil), gin.H{"status": status})
		return
	}
	c.JSON(http.StatusOK, status)
}
