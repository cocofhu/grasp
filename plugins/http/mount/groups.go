// Package mount describes the HTTP mounting points after scope middleware is installed.
package mount

import "github.com/gin-gonic/gin"

// Groups is created once for a server. Conversation uses the authenticated
// API group. Embed is scoped to the conversation bound to the embed ticket.
type Groups struct {
	Public                   *gin.Engine
	API, Conversation, Embed *gin.RouterGroup
	Claim                    func(group *gin.RouterGroup, method, path string, scope ...gin.HandlerFunc)
}
