// Package routes publishes the selected gateway's status to signed-in users.
package routes

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/ssh-gateway/api"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}

type Host interface {
	AuthenticatedUsername(*gin.Context) (string, bool)
	IsAdmin(context.Context, string) bool
	HasSSHKey(context.Context, string) bool
}

type Inputs struct {
	Gateway api.Gateway
}

func Mount(g Groups, host Host, in Inputs) {
	g.Authenticated().GET("/ssh-gateway", func(c *gin.Context) {
		username, ok := host.AuthenticatedUsername(c)
		if !ok {
			return
		}
		var info *api.Info
		if in.Gateway != nil {
			info = in.Gateway.Info()
		}
		if info == nil {
			c.JSON(http.StatusOK, gin.H{"enabled": false})
			return
		}
		ctx := c.Request.Context()
		c.JSON(http.StatusOK, gin.H{
			"enabled":            true,
			"host":               info.PublicHost,
			"port":               info.PublicPort,
			"hostKeyFingerprint": info.HostKeyFingerprint,
			"adminsOnly":         info.AdminsOnly,
			"allowed":            !info.AdminsOnly || host.IsAdmin(ctx, username),
			"hasKey":             host.HasSSHKey(ctx, username),
		})
	})
}
