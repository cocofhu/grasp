package handlers

import (
	"errors"

	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
	"net/http"
)

func (h *Handlers) CreateReviewShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	var body createShareBody
	_ = c.ShouldBindJSON(&body)
	res, err := h.GateShare.Review.Create(c.Request.Context(), c.Param("id"), c.Param("nodeId"), body.TTLTier, body.PermissionPreset, h.shareActor(c), h.shareOrigin(c))
	if err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) GetReviewShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	st, err := h.GateShare.Review.Status(c.Request.Context(), c.Param("id"), c.Param("nodeId"))
	if err != nil && !errors.Is(err, gateshare.ErrReviewNotPending) && !errors.Is(err, gateshare.ErrRunEnded) && !errors.Is(err, gateshare.ErrUsedReadonly) {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, st)
}

func (h *Handlers) RegenReviewShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	res, err := h.GateShare.Review.Regenerate(c.Request.Context(), c.Param("id"), c.Param("nodeId"), h.shareActor(c), h.shareOrigin(c))
	if err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) RevokeReviewShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	if err := h.GateShare.Review.Revoke(c.Request.Context(), c.Param("id"), c.Param("nodeId"), h.shareActor(c)); err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": shareapi.StateRevoked})
}
