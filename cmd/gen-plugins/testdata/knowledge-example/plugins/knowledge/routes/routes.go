// Package routes contributes the authenticated catalog endpoint.
package routes

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Inputs struct {
	Find func(context.Context, string) (string, error) `cap:"knowledge.search"`
}

func Mount(g mount.Groups, in Inputs) {
	g.API.GET("/knowledge", func(c *gin.Context) {
		result, err := in.Find(c.Request.Context(), c.Query("q"))
		if err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.JSON(http.StatusOK, gin.H{"result": result})
	})
}
