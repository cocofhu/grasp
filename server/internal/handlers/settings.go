package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/cocofhu/grasp/internal/auth"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

type updateSettingsBody struct {
	SandboxIdleTTLMin *int    `json:"sandbox_idle_ttl_minutes"`
	MaxSandboxes      *int    `json:"max_sandboxes"`
	NodeAutoRetryMax  *int    `json:"node_auto_retry_max"`
	SandboxMemoryMB   *int    `json:"sandbox_memory_mb"`
	AgentIdleMin      *int    `json:"agent_idle_timeout_minutes"`
	BrandProductName  *string `json:"brand_product_name"`
	BrandHomeSubtitle *string `json:"brand_home_subtitle"`
}

// GetSettings returns scheduling params and instance brand overrides to every
// authenticated shell user.
func (h *Handlers) GetSettings(c *gin.Context) {
	h.writeSettings(c, h.Settings.Effective(), h.memoryMode(c.Request.Context()))
}

func (h *Handlers) memoryMode(ctx context.Context) sandbox.MemoryMode {
	if h.Sbx == nil || h.Sbx.Manager() == nil || h.Sbx.Manager().Gateway() == nil {
		return sandbox.MemoryUnavailable
	}
	return h.Sbx.Manager().Gateway().MemoryMode(ctx)
}

func (h *Handlers) writeSettings(c *gin.Context, items []services.SettingItem, mode sandbox.MemoryMode) {
	for i := range items {
		if items[i].Key == services.KeySandboxMemoryMB && mode != sandbox.MemoryAdjustable {
			items[i].Locked = true
			items[i].LockReason = mode
		}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "brand": h.Settings.Brand()})
}

// UpdateSettings persists a patch of platform scheduling params and applies
// them at runtime. Only keys present are changed; env-locked keys are ignored.
func (h *Handlers) UpdateSettings(c *gin.Context) {
	var body updateSettingsBody
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	if (body.BrandProductName != nil || body.BrandHomeSubtitle != nil) && !h.requireAdmin(c) {
		return
	}
	mode := h.memoryMode(c.Request.Context())
	if body.SandboxMemoryMB != nil {
		switch mode {
		case sandbox.MemoryTemplate:
			c.JSON(http.StatusBadRequest, gin.H{"error": "沙箱内存由网关模板决定"})
			return
		case sandbox.MemoryUnavailable:
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "暂时无法确认网关是否支持调整内存"})
			return
		}
	}
	patch := map[string]int{}
	for key, value := range map[string]*int{
		services.KeySandboxIdleTTLMin: body.SandboxIdleTTLMin,
		services.KeyMaxSandboxes:      body.MaxSandboxes,
		services.KeyNodeAutoRetryMax:  body.NodeAutoRetryMax,
		services.KeySandboxMemoryMB:   body.SandboxMemoryMB,
		services.KeyAgentIdleMin:      body.AgentIdleMin,
	} {
		if value != nil {
			patch[key] = *value
		}
	}
	items, err := h.Settings.UpdateWithBrand(patch, services.BrandPatch{
		ProductName: body.BrandProductName, HomeSubtitle: body.BrandHomeSubtitle,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.writeSettings(c, items, mode)
}

// requireAdmin writes 403 and returns false unless the session is an admin.
func (h *Handlers) requireAdmin(c *gin.Context) bool {
	sess, ok := auth.GetSession(c)
	if !ok || h.Auth == nil || !h.Auth.IsAdmin(sess.Username) {
		c.JSON(http.StatusForbidden, gin.H{"error": "admin required"})
		return false
	}
	return true
}
