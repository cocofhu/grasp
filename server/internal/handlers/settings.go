package handlers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/gin-gonic/gin"
)

// GetSettings returns scheduling params and instance brand overrides to every
// authenticated shell user.
func (h *Handlers) GetSettings(c *gin.Context) {
	items := h.Settings.Effective()
	c.JSON(http.StatusOK, workspaceapi.SettingsResponse{Items: items, Brand: h.Settings.Brand()})
}

// UpdateSettings persists a patch of platform scheduling params and applies
// them at runtime. Only keys present are changed; env-locked keys are ignored.
func (h *Handlers) UpdateSettings(c *gin.Context) {
	var body workspaceapi.SettingsPatch
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(c, errInvalidRequestBody)
		return
	}
	if (body.BrandProductName != nil || body.BrandHomeSubtitle != nil) && !h.requireAdmin(c) {
		return
	}
	patch := map[string]int{}
	for key, value := range map[string]*int{
		workspaceapi.KeySandboxIdleTTLMin: body.SandboxIdleTTLMin,
		workspaceapi.KeyMaxSandboxes:      body.MaxSandboxes,
		workspaceapi.KeyNodeAutoRetryMax:  body.NodeAutoRetryMax,
		workspaceapi.KeySandboxMemoryMB:   body.SandboxMemoryMB,
		workspaceapi.KeyAgentIdleMin:      body.AgentIdleMin,
	} {
		if value != nil {
			patch[key] = *value
		}
	}
	items, err := h.Settings.UpdateWithBrand(patch, workspaceapi.BrandPatch{
		ProductName: body.BrandProductName, HomeSubtitle: body.BrandHomeSubtitle,
	})
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, workspaceapi.SettingsResponse{Items: items, Brand: h.Settings.Brand()})
}

// requireAdmin writes 403 and returns false unless the session is an admin.
func (h *Handlers) requireAdmin(c *gin.Context) bool {
	sess, ok := auth.GetSession(c)
	if !ok || h.Auth == nil || !h.Auth.IsAdmin(c.Request.Context(), sess.Username) {
		writeError(c, apperr.New(http.StatusForbidden, apperr.AdminRequired, "admin required", nil))
		return false
	}
	return true
}
