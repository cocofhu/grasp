package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
)

func (h *handlers) listConnections(c *gin.Context) {
	items, err := h.Connections.List()
	if err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *handlers) getConnection(c *gin.Context) {
	item, err := h.Connections.Get(c.Param("connectionId"))
	if err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *handlers) listConnectionModels(c *gin.Context) {
	models, err := h.Connections.DiscoverModels(c.Request.Context(), c.Param("connectionId"))
	if errors.Is(err, modelconfigapi.ErrModelDiscovery) {
		h.WriteError(c, apperr.Wrap(err, http.StatusBadGateway, agentcodes.ModelDiscoveryFailed, "The models for this connection could not be loaded", nil))
		return
	}
	if err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": models})
}

func (h *handlers) createConnection(c *gin.Context) {
	var input modelrouting.Connection
	if err := c.ShouldBindJSON(&input); err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, agentcodes.ModelConnectionRequestInvalid, "invalid model connection request", nil))
		return
	}
	item, err := h.Connections.Create(input)
	if err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *handlers) updateConnection(c *gin.Context) {
	var input modelrouting.Connection
	if err := c.ShouldBindJSON(&input); err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, agentcodes.ModelConnectionRequestInvalid, "invalid model connection request", nil))
		return
	}
	item, err := h.Connections.Update(c.Param("connectionId"), input)
	if err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *handlers) deleteConnection(c *gin.Context) {
	if err := h.Connections.Delete(c.Param("connectionId")); err != nil {
		h.writeModelConnectionErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": statusOK})
}

func (h *handlers) toolCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": toolpolicy.Capabilities()})
}

func (h *handlers) writeModelConnectionErr(c *gin.Context, err error) {
	switch {
	case apperr.IsCode(err, apperr.RequestConflict):
		h.WriteError(c, err)
	case errors.Is(err, modelconfigapi.ErrModelConnectionNotFound), errors.Is(err, credentialapi.ErrCredentialNotFound):
		h.WriteErrorStatus(c, http.StatusNotFound, err)
	case errors.Is(err, modelconfigapi.ErrModelConnectionInvalid), errors.Is(err, modelconfigapi.ErrModelBindingInvalid):
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
	default:
		h.WriteError(c, apperr.New(http.StatusInternalServerError, agentcodes.ModelConnectionFailed, "model connection operation failed", nil))
	}
}
