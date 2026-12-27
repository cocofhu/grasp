package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// Turn handles one operation per stream. Observe has no prompt input and can
// only adopt the existing admission or fence an earlier delayed start.
func Turn(chats *service.ChatManager, generation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		op := c.Query("operation")
		chat := c.Query("chat")
		epoch, err := strconv.ParseInt(c.Query("epoch"), 10, 64)
		if !link.IsTurnOperation(op) || chat == "" || epoch <= 0 || err != nil || c.GetHeader("X-Grasp-Generation") == "" {
			c.Status(http.StatusBadRequest)
			return
		}
		calls, lookup := c.GetQueryArray("receiptCallId")
		cursor := c.Query("after")
		if (c.Request.URL.Path == link.TurnStartPath || lookup) && cursor == "" {
			cursor = "0"
		}
		after, err := strconv.Atoi(cursor)
		if err != nil || after < 0 || (c.Request.URL.Path == link.TurnStartPath && after != 0) {
			c.Status(http.StatusBadRequest)
			return
		}
		b, ok := chats.Get(chat)
		if !ok || generation != c.GetHeader("X-Grasp-Generation") {
			c.Status(http.StatusConflict)
			return
		}
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		intent := service.Operation{OpID: op, Epoch: epoch}
		receipt := link.TurnReceipt{Op: link.TurnAccepted, OpID: op, Epoch: epoch, Generation: generation, ChatID: chat, After: after}
		if lookup {
			if c.Request.URL.Path == link.TurnObservePath {
				b.WriteActionSnapshot(conn, receipt, calls)
			}
			return
		}
		if c.Request.URL.Path == link.TurnStartPath {
			if !startTurn(b, conn, intent) {
				return
			}
		} else {
			admitted, err := b.ObservePrompt(intent)
			if err != nil {
				return
			}
			if !admitted {
				receipt.Op = link.TurnRetired
				_ = conn.WriteJSON(receipt)
				return
			}
		}
		if !b.RegisterTurn(conn, receipt) {
			return
		}
		defer b.UnregisterClient(conn)
		readControls(conn, b, intent)
	}
}

func startTurn(b *service.Bridge, conn *websocket.Conn, op service.Operation) bool {
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	_, raw, err := conn.ReadMessage()
	_ = conn.SetReadDeadline(time.Time{})
	var req struct {
		service.Operation
		Op string `json:"op"`
	}
	if err != nil || json.Unmarshal(raw, &req) != nil || req.Op != link.TurnStart || req.Operation != op {
		return false
	}
	_, err = handleChat(b, raw)
	return err == nil
}

// Forward only controls for the adopted execution. A delayed owner is also
// checked against the live bridge fence when the control is applied.
func readControls(conn *websocket.Conn, b *service.Bridge, expected service.Operation) {
	for {
		var body struct {
			service.Operation
			Op      string                `json:"op"`
			SteerID string                `json:"steerId"`
			Text    string                `json:"text"`
			Images  []service.PromptImage `json:"images"`
		}
		if conn.ReadJSON(&body) != nil || body.Operation != expected {
			return
		}
		switch body.Op {
		case "cancel":
			b.CancelPromptOp(expected)
		case "steer":
			go b.SteerTurn(expected, body.SteerID, body.Text, body.Images)
		default:
			return
		}
	}
}
