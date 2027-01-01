package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// GetSettings displays startup limits alongside the current brand.
func (h *Handlers) GetSettings(c *gin.Context) {
	settings, err := h.Settings.Read()
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

// UpdateSettings accepts only branding changes.
func (h *Handlers) UpdateSettings(c *gin.Context) {
	patch, ok := decodeObject[installationapi.BrandPatch](http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if !ok {
		writeError(c, errInvalidRequestBody)
		return
	}
	if !h.RequireAdmin(c) {
		return
	}
	if err := h.Settings.UpdateBrand(*patch); err != nil {
		writeError(c, err)
		return
	}
	h.GetSettings(c)
}

// RequireAdmin writes 403 and returns false unless the session is an admin.
func (h *Handlers) RequireAdmin(c *gin.Context) bool {
	sess, ok := auth.GetSession(c)
	if !ok || h.Auth == nil || !h.Auth.IsAdmin(c.Request.Context(), sess.Username) {
		writeError(c, apperr.New(http.StatusForbidden, identitycodes.AdminRequired, "admin required", nil))
		return false
	}
	return true
}
