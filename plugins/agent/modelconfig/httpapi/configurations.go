package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func (h *handlers) listConfigurations(c *gin.Context) {
	items, err := h.Configurations.List()
	if err != nil {
		h.writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *handlers) getConfiguration(c *gin.Context) {
	item, err := h.Configurations.Get(c.Param("configurationId"))
	if err != nil {
		h.writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *handlers) createConfiguration(c *gin.Context) {
	var input modelrouting.Configuration
	if err := c.ShouldBindJSON(&input); err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, agentcodes.ModelConfigRequestInvalid, "invalid model configuration request", nil))
		return
	}
	item, err := h.Configurations.Create(input)
	if err != nil {
		h.writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *handlers) updateConfiguration(c *gin.Context) {
	var input modelrouting.Configuration
	if err := c.ShouldBindJSON(&input); err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, agentcodes.ModelConfigRequestInvalid, "invalid model configuration request", nil))
		return
	}
	item, err := h.Configurations.Update(c.Param("configurationId"), input)
	if err != nil {
		h.writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *handlers) deleteConfiguration(c *gin.Context) {
	if err := h.Configurations.Delete(c.Param("configurationId")); err != nil {
		h.writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": statusOK})
}

func (h *handlers) writeModelConfigurationErr(c *gin.Context, err error) {
	switch {
	case apperr.IsCode(err, apperr.RequestConflict):
		h.WriteError(c, err)
	case errors.Is(err, modelconfigapi.ErrModelConfigurationNotFound):
		h.WriteErrorStatus(c, http.StatusNotFound, err)
	case errors.Is(err, modelconfigapi.ErrModelConfigurationInvalid), errors.Is(err, modelconfigapi.ErrModelBindingInvalid):
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
	default:
		h.WriteError(c, apperr.New(http.StatusInternalServerError, agentcodes.ModelConfigurationFailed, "model configuration operation failed", nil))
	}
}
