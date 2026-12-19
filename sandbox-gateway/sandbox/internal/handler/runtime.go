package handler

import (
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Runtime interface {
	RuntimeBusy() (bool, string)
	RuntimeActivity() (bool, string)
}

// RuntimeBusy answers services.sh restart backend --if-idle. It skips the
// password guard, so it only serves loopback callers.
func RuntimeBusy(chats Runtime) gin.HandlerFunc {
	return runtimeProbe(chats.RuntimeBusy)
}

func RuntimeActivity(chats Runtime) gin.HandlerFunc {
	return runtimeProbe(chats.RuntimeActivity)
}

func runtimeProbe(probe func() (bool, string)) gin.HandlerFunc {
	return func(c *gin.Context) {
		host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			c.Status(http.StatusForbidden)
			return
		}
		busy, reason := probe()
		c.JSON(http.StatusOK, gin.H{"busy": busy, "reason": reason})
	}
}
