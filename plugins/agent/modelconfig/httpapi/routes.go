// Package httpapi serves the installation model connections and configurations.
package httpapi

import (
	"github.com/gin-gonic/gin"

	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
)

const statusOK = "ok"

// Config wires the model metadata services and shared API error writers.
type Config struct {
	Connections      modelconfigapi.Connections
	Configurations   modelconfigapi.Configurations
	WriteError       func(*gin.Context, error)
	WriteErrorStatus func(*gin.Context, int, error)
}

// Register adds the model configuration routes to the authenticated route group.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/installation/model-connections", h.listConnections)
	api.POST("/installation/model-connections", h.createConnection)
	api.GET("/installation/model-connections/:connectionId", h.getConnection)
	api.GET("/installation/model-connections/:connectionId/models", h.listConnectionModels)
	api.PUT("/installation/model-connections/:connectionId", h.updateConnection)
	api.PATCH("/installation/model-connections/:connectionId", h.updateConnection)
	api.DELETE("/installation/model-connections/:connectionId", h.deleteConnection)
	api.GET("/installation/model-configurations", h.listConfigurations)
	api.POST("/installation/model-configurations", h.createConfiguration)
	api.GET("/installation/model-configurations/:configurationId", h.getConfiguration)
	api.PUT("/installation/model-configurations/:configurationId", h.updateConfiguration)
	api.DELETE("/installation/model-configurations/:configurationId", h.deleteConfiguration)
	api.GET("/installation/tool-capabilities", h.toolCapabilities)
}

type handlers struct{ Config }
