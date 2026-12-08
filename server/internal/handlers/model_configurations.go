package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/gin-gonic/gin"
)

// ModelConfigurationHandlers exposes saved tool/model combinations without secrets.
type ModelConfigurationHandlers struct {
	Service modelconfigapi.Configurations
}

func (h *ModelConfigurationHandlers) List(c *gin.Context) {
	items, err := h.Service.List()
	if err != nil {
		writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *ModelConfigurationHandlers) Get(c *gin.Context) {
	item, err := h.Service.Get(c.Param("configurationId"))
	if err != nil {
		writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ModelConfigurationHandlers) Create(c *gin.Context) {
	var input modelrouting.Configuration
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ModelConfigRequestInvalid, "invalid model configuration request", nil))
		return
	}
	item, err := h.Service.Create(input)
	if err != nil {
		writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *ModelConfigurationHandlers) Update(c *gin.Context) {
	var input modelrouting.Configuration
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ModelConfigRequestInvalid, "invalid model configuration request", nil))
		return
	}
	item, err := h.Service.Update(c.Param("configurationId"), input)
	if err != nil {
		writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ModelConfigurationHandlers) Delete(c *gin.Context) {
	if err := h.Service.Delete(c.Param("configurationId")); err != nil {
		writeModelConfigurationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}

func writeModelConfigurationErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, modelconfigapi.ErrModelConfigurationNotFound):
		writeErrorStatus(c, http.StatusNotFound, err)
	case errors.Is(err, modelconfigapi.ErrModelConfigurationInvalid), errors.Is(err, modelconfigapi.ErrModelBindingInvalid):
		writeErrorStatus(c, http.StatusBadRequest, err)
	default:
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.ModelConfigurationFailed, "model configuration operation failed", nil))
	}
}
