package routes

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/desktop-browser/browser"
)

// serveDesktopAudio relays the sandbox's PCM frames (vnc-ws /audio) to the
// viewer. The upstream is dialed before upgrading so an image without sound
// answers with a plain error instead of an empty stream.
func serveDesktopAudio(c *gin.Context, open func() (*websocket.Conn, error)) {
	upstream, err := open()
	if errors.Is(err, browser.ErrViewerClosed) {
		c.String(http.StatusGone, "desktop viewer unavailable")
		return
	}
	if err != nil {
		c.String(http.StatusServiceUnavailable, "desktop audio unavailable")
		return
	}
	defer func() { _ = upstream.Close() }()

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Debug().Err(err).Msg("desktop audio websocket upgrade failed")
		return
	}
	defer func() { _ = conn.Close() }()

	go func() {
		defer func() { _ = upstream.Close() }()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	for {
		msgType, data, err := upstream.ReadMessage()
		if err != nil {
			return
		}
		if msgType != websocket.BinaryMessage {
			continue
		}
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
			return
		}
	}
}
