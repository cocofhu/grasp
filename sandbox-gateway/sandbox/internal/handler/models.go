package handler

import (
	"net/http"
	"strings"

	"backend/internal/i18n"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
)

// ModelsGET 返回可用模型列表、默认模型与 ?chat= 会话的当前模型。
// current 为该会话实际使用的模型（会话选择 → 默认模型 → 空即 auto）；selected 为会话显式选择（空即跟随默认）。
func ModelsGET(chats *service.ChatManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		bridge := chatFromQuery(c, chats)
		if bridge == nil {
			return
		}
		models, configured, err := service.ChatModelList()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_, reasoningEfforts := bridge.ReasoningOptions(bridge.EffectiveModel())
		c.JSON(http.StatusOK, gin.H{
			"models":           models,
			"configured":       configured,
			"current":          bridge.EffectiveModel(),
			"selected":         bridge.Model(),
			"default":          chats.DefaultModel(),
			"fixed":            false,
			"reasoningEffort":  bridge.ReasoningEffort(),
			"reasoningEfforts": reasoningEfforts,
			"serviceTier":      bridge.ServiceTier(),
			"serviceTiers":     service.ServiceTiers(bridge.EffectiveModel()),
		})
	}
}

// ModelPOST 设置 ?chat= 会话的模型并只重启该会话；model 为空串表示恢复跟随默认模型。
func ModelPOST(chats *service.ChatManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		bridge := chatFromQuery(c, chats)
		if bridge == nil {
			return
		}
		var body struct {
			Model           *string `json:"model"`
			ReasoningEffort *string `json:"reasoningEffort"`
			ServiceTier     *string `json:"serviceTier"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON"})
			return
		}
		model := bridge.Model()
		if body.Model != nil {
			model = strings.TrimSpace(*body.Model)
		}
		if !service.ModelSelectable(model) {
			c.JSON(http.StatusBadRequest, gin.H{"error": i18n.T(i18n.ModelNotConfigured)})
			return
		}
		effectiveModel := model
		if effectiveModel == "" {
			effectiveModel = chats.DefaultModel()
		}
		effort := bridge.ReasoningEffort()
		if body.ReasoningEffort != nil {
			effort = strings.TrimSpace(*body.ReasoningEffort)
			if !bridge.ReasoningEffortSelectable(effectiveModel, effort) {
				c.JSON(http.StatusBadRequest, gin.H{"error": i18n.T(i18n.ModelEffortUnsupported)})
				return
			}
		} else if !bridge.ReasoningEffortSelectable(effectiveModel, effort) {
			effort = ""
		}
		tier := bridge.ServiceTier()
		if body.ServiceTier != nil {
			tier = strings.TrimSpace(*body.ServiceTier)
			if !service.ServiceTierSelectable(effectiveModel, tier) {
				c.JSON(http.StatusBadRequest, gin.H{"error": i18n.T(i18n.ModelTierUnsupported), "code": "service_tier_unavailable"})
				return
			}
		} else if !service.ServiceTierSelectable(effectiveModel, tier) {
			tier = ""
		}
		sess, resumed, err := bridge.SwitchModelSettings(model, effort, &tier)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		bridge.Broadcast(bridge.ConnectedPayload(sess))
		bridge.BroadcastQueueState()
		c.JSON(http.StatusOK, gin.H{
			"model":     bridge.EffectiveModel(),
			"selected":  bridge.Model(),
			"sessionId": sess.SessionID(),
			// resumed: the Agent continues its native conversation under the new
			// settings, so the platform need not resend the dialogue.
			"resumed":         resumed,
			"reasoningEffort": bridge.ReasoningEffort(),
			"serviceTier":     bridge.ServiceTier(),
			"serviceTiers":    service.ServiceTiers(bridge.EffectiveModel()),
		})
	}
}
