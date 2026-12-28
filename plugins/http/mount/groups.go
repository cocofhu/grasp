// Package mount describes the HTTP mounting points after scope middleware is installed.
package mount

import (
	"slices"

	"github.com/gin-gonic/gin"
)

// Groups is created once for a server. Conversation uses the authenticated
// API group. Embed is nil unless both Web and Page Harness are selected.
// When present it is scoped to the conversation bound to the embed ticket.
type Groups struct {
	parts                    []string
	Public                   *gin.Engine
	Drawer                   Drawer
	API, Conversation, Embed *gin.RouterGroup
}

// WithParts scopes this copy to the owner's selected build parts.
func (g Groups) WithParts(parts ...string) Groups { g.parts = parts; return g }
func (g Groups) HasPart(name string) bool         { return slices.Contains(g.parts, name) }

// Authenticated returns the API group after the installation middleware.
func (g Groups) Authenticated() *gin.RouterGroup   { return g.API }
func (g Groups) SessionAPI() *gin.RouterGroup      { return g.Conversation }
func (g Groups) EmbeddedSession() *gin.RouterGroup { return g.Embed }
