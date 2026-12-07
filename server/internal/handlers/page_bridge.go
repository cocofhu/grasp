package handlers

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/pagebridge"
	"github.com/cocofhu/grasp/internal/share/compat/embed"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const wsWriteTimeout = 10 * time.Second

// wsWriter serializes writes on a websocket shared by the event loop and
// page-bridge frames sent from tool-call goroutines.
type wsWriter struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (w *wsWriter) write(b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	return w.conn.WriteMessage(websocket.TextMessage, b)
}

// sessionTurnOwner is the page owner for a logged-in request.
func sessionTurnOwner(c *gin.Context) string {
	return pagebridge.UserOwner(c.GetString("auth_username"))
}

// publicTurnOwner is the page owner behind a share token or drawer token. A
// drawer minted by a logged-in user belongs to that user, so the same person
// can chat from the workbench and have the agent act on their preview page.
func (h *Handlers) publicTurnOwner(token, lane string) string {
	token = strings.TrimSpace(token)
	if !embed.IsSessionToken(token) {
		owner := pagebridge.TokenOwner("share", token)
		if owner != "" && lane != "" {
			owner += ":" + lane
		}
		return owner
	}
	if h.Embed != nil {
		if c, ok := h.Embed.LookupSession(token); ok && c.Kind == models.EmbedKindSession {
			if o := pagebridge.UserOwner(c.Username); o != "" {
				return o
			}
		}
	}
	return pagebridge.TokenOwner("embed", token)
}

// publicPageFrame is a drawer → server page-bridge frame.
//
//	{"type":"page_control","on":true,"visible":true,"tab":"k3x9"}
//	{"type":"page_result","id":"c7","ok":true,"state":{...}}
type publicPageFrame struct {
	Type    pageBridgeMessage `json:"type"`
	On      bool              `json:"on"`
	Visible bool              `json:"visible"`
	Tab     string            `json:"tab"`
	ID      string            `json:"id"`
	OK      bool              `json:"ok"`
	Code    string            `json:"code"`
	Params  map[string]any    `json:"params"`
	Error   string            `json:"error"`
	Note    string            `json:"note"`
	State   map[string]any    `json:"state"`
}

func handlePublicPageFrame(pc *pagebridge.Conn, data []byte) {
	if pc == nil {
		return
	}
	var f publicPageFrame
	if json.Unmarshal(data, &f) != nil {
		return
	}
	switch f.Type {
	case pageBridgeMessagePageControl:
		pc.SetTab(f.Tab)
		pc.SetControl(f.On, f.Visible)
	case pageBridgeMessagePageResult:
		if f.ID != "" {
			pc.Deliver(f.ID, pagebridge.Result{OK: f.OK, Code: f.Code, Params: f.Params, Error: f.Error, Note: f.Note, State: f.State})
		}
	}
}
