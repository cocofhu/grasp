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

// Turn admits one operation at a time. Observe has no prompt input and can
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
		receipt := link.TurnReceipt{Op: link.TurnAccepted, OpID: op, Epoch: epoch, Generation: generation, ChatID: chat, After: after}
		serveTurn(c, conn, b, receipt, calls)
	}
}

func serveTurn(c *gin.Context, conn *websocket.Conn, b *service.Bridge, receipt link.TurnReceipt, calls []string) {
	intent := service.Operation{OpID: receipt.OpID, Epoch: receipt.Epoch}
	if c.Request.URL.Query().Has("final") {
		if len(calls) == 0 && c.Request.URL.Path == link.TurnObservePath && c.Query("final") == "1" && b.CheckDelivery(intent, receipt.After) {
			serveDelivery(conn, b, receipt, true)
		}
		return
	}
	if len(calls) != 0 {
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
	reuse := c.Request.URL.Path == link.TurnStartPath && c.Query("reuse") == link.TurnReuseV1
	for {
		released := serveDelivery(conn, b, receipt, false)
		b.UnregisterClient(conn)
		if !reuse || !released || !nextStart(conn, b, &receipt) || !b.RegisterTurn(conn, receipt) {
			return
		}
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

// nextStart runs only between a confirmed release and the next admission.
// The supervisor has consumed the grant. Keep using the original chat and
// Worker generation. Ignore repeated ACKs caused by a crossing reminder.
func nextStart(conn *websocket.Conn, b *service.Bridge, receipt *link.TurnReceipt) bool {
	for {
		kind, raw, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage {
			return false
		}
		var req struct {
			service.Operation
			Op string `json:"op"`
		}
		if json.Unmarshal(raw, &req) != nil {
			return false
		}
		if req.Op == link.TurnAck && req.OpID == receipt.OpID && req.Epoch == receipt.Epoch {
			continue
		}
		if req.Op != link.TurnStart || !link.IsTurnOperation(req.OpID) || req.OpID == receipt.OpID || req.Epoch <= receipt.Epoch {
			return false
		}
		if _, err := handleChat(b, raw); err != nil {
			return false
		}
		receipt.OpID, receipt.Epoch = req.OpID, req.Epoch
		return true
	}
}
