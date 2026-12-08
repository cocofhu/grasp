package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/gin-gonic/gin"
)

// ModelConnectionHandlers is registered inside the existing authenticated
// workspace router; it exposes metadata only and never resolves secret values.
type ModelConnectionHandlers struct {
	Service modelconfigapi.Connections
}

func (h *ModelConnectionHandlers) List(c *gin.Context) {
	items, err := h.Service.List()
	if err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *ModelConnectionHandlers) Get(c *gin.Context) {
	item, err := h.Service.Get(c.Param("connectionId"))
	if err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ModelConnectionHandlers) Models(c *gin.Context) {
	models, err := h.Service.DiscoverModels(c.Request.Context(), c.Param("connectionId"))
	if errors.Is(err, modelconfigapi.ErrModelDiscovery) {
		_ = c.Error(err)
		writeCodedError(c, apperr.New(http.StatusOK, apperr.ModelDiscoveryFailed, "The models for this connection could not be loaded", nil), gin.H{"models": []modelrouting.Model{}})
		return
	}
	if err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": models})
}

func (h *ModelConnectionHandlers) Create(c *gin.Context) {
	var input modelrouting.Connection
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ModelConnectionRequestInvalid, "invalid model connection request", nil))
		return
	}
	item, err := h.Service.Create(input)
	if err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *ModelConnectionHandlers) Update(c *gin.Context) {
	var input modelrouting.Connection
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ModelConnectionRequestInvalid, "invalid model connection request", nil))
		return
	}
	item, err := h.Service.Update(c.Param("connectionId"), input)
	if err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *ModelConnectionHandlers) Delete(c *gin.Context) {
	if err := h.Service.Delete(c.Param("connectionId")); err != nil {
		writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}

func (h *ModelConnectionHandlers) Capabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": modelrouting.Capabilities()})
}

func writeModelConnectionErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, modelconfigapi.ErrModelConnectionNotFound), errors.Is(err, credentialapi.ErrCredentialNotFound):
		writeErrorStatus(c, http.StatusNotFound, err)
	case errors.Is(err, modelconfigapi.ErrModelConnectionInvalid), errors.Is(err, modelconfigapi.ErrModelBindingInvalid):
		writeErrorStatus(c, http.StatusBadRequest, err)
	default:
		writeError(c, apperr.New(http.StatusInternalServerError, apperr.ModelConnectionFailed, "model connection operation failed", nil))
	}
}
