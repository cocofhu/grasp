package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// GetSettings returns scheduling params and instance brand overrides to every
// authenticated shell user.
func (h *Handlers) GetSettings(c *gin.Context) {
	items := h.Settings.Effective()
	c.JSON(http.StatusOK, installationapi.SettingsResponse{Items: items, Brand: h.Settings.Brand()})
}

// UpdateSettings persists a patch of platform scheduling params and applies
// them at runtime. Only keys present are changed; env-locked keys are ignored.
func (h *Handlers) UpdateSettings(c *gin.Context) {
	body, ok := decodeObject[installationapi.SettingsPatch](http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if !ok {
		writeError(c, errInvalidRequestBody)
		return
	}
	if (body.BrandProductName != nil || body.BrandHomeSubtitle != nil) && !h.RequireAdmin(c) {
		return
	}
	patch := map[string]int{}
	for key, value := range map[string]*int{
		installationapi.KeySandboxIdleTTLMin: body.SandboxIdleTTLMin,
		installationapi.KeyMaxSandboxes:      body.MaxSandboxes,
		installationapi.KeySandboxMemoryMB:   body.SandboxMemoryMB,
		installationapi.KeyAgentIdleMin:      body.AgentIdleMin,
	} {
		if value != nil {
			patch[key] = *value
		}
	}
	items, err := h.Settings.UpdateWithBrand(patch, installationapi.BrandPatch{
		ProductName: body.BrandProductName, HomeSubtitle: body.BrandHomeSubtitle,
	})
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, installationapi.SettingsResponse{Items: items, Brand: h.Settings.Brand()})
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
