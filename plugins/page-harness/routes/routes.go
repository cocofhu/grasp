// Package routes publishes the cooperative script on the platform origin.
package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface {
	PageHarnessScript() []byte
}

func Mount(groups mount.Groups, h Handlers) {
	groups.Public.GET("/preview-pick.js", func(c *gin.Context) {
		script := h.PageHarnessScript()
		if len(script) == 0 {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Cross-Origin-Resource-Policy", "cross-origin")
		c.Data(http.StatusOK, "application/javascript; charset=utf-8", script)
	})
}
