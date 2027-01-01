package mount

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

// PageHarness supplies the picker independently of the optional Web drawer.
type PageHarness struct {
	Head      func(webEnabled bool) string
	Script    []byte
	NewDrawer DrawerFactory
}

type DrawerFactory func(DrawerHost) Drawer

// Drawer handles credentials only for the dedicated preview endpoints.
type Drawer interface {
	Issue(*gin.Context)
	Redeem(*gin.Context)
	Origin(*gin.Context, string)
	Authorize(*gin.Context)
	Chat(*gin.Context)
}

// DrawerHost exposes the current conversation and preview bindings. These
// callbacks read the live services, which are bound after plugin installation.
type DrawerHost struct {
	OwnedSession   func(*gin.Context) (sessionID, user string, ok bool)
	PreviewSession func(sessionID, user string) (sandboxID uint, active bool)
	DirectOrigin   func(context.Context, string) string
	WriteError     func(*gin.Context, error)
	ServeChat      func(*gin.Context, string, string, time.Time, uint)
}

// DrawerUserKey is set only on the authenticated conversation group.
const DrawerUserKey = "conversation_embed_user"
