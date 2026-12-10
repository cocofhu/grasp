// Package httpapi serves the workspace model connections and configurations.
package httpapi

import (
	"github.com/cocofhu/grasp/internal/apperr"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"

	"github.com/gin-gonic/gin"
)

const statusOK = "ok"

// Config wires the model metadata services and shared API error writers.
type Config struct {
	Connections      modelconfigapi.Connections
	Configurations   modelconfigapi.Configurations
	WriteError       func(*gin.Context, error)
	WriteErrorStatus func(*gin.Context, int, error)
	WriteCodedError  func(*gin.Context, *apperr.Error, gin.H)
}

// Register adds the model configuration routes to the workspace session group.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/workspace/model-connections", h.listConnections)
	api.POST("/workspace/model-connections", h.createConnection)
	api.GET("/workspace/model-connections/:connectionId", h.getConnection)
	api.GET("/workspace/model-connections/:connectionId/models", h.listConnectionModels)
	api.PUT("/workspace/model-connections/:connectionId", h.updateConnection)
	api.PATCH("/workspace/model-connections/:connectionId", h.updateConnection)
	api.DELETE("/workspace/model-connections/:connectionId", h.deleteConnection)
	api.GET("/workspace/model-configurations", h.listConfigurations)
	api.POST("/workspace/model-configurations", h.createConfiguration)
	api.GET("/workspace/model-configurations/:configurationId", h.getConfiguration)
	api.PUT("/workspace/model-configurations/:configurationId", h.updateConfiguration)
	api.DELETE("/workspace/model-configurations/:configurationId", h.deleteConfiguration)
	api.GET("/workspace/tool-capabilities", h.toolCapabilities)
}

type handlers struct{ Config }
