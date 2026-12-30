package handler

import (
	"time"

	"backend/internal/service"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

// Reminders are scoped to this socket. The operation log outlives it.
// On a dedicated receipt check there are no live events or native controls.
func serveDelivery(conn *websocket.Conn, b *service.Bridge, stream link.TurnReceipt, check bool) bool {
	write := func(d link.TurnDelivery) error {
		if !check {
			return b.WriteJSONWS(conn, d)
		}
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(d)
	}
	if check {
		d, ok := b.Delivery(stream)
		if !ok || write(d) != nil || d.Op == link.TurnReleased {
			return false
		}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if d, ok := b.Delivery(stream); ok {
					if d.Op == link.TurnReleased {
						return
					}
					if write(d) != nil {
						_ = conn.Close()
						return
					}
				}
			}
		}
	}()
	ack, ok := readControls(conn, b, stream, check)
	close(stop)
	<-done
	if ok && b.Acknowledge(stream, ack) {
		ack.Op = link.TurnReleased
		if check {
			return write(ack) == nil
		}
		return b.ReleaseClient(conn, ack) == nil
	}
	return false
}

// Forward only controls for the adopted execution. The live bridge fence
// is checked again when applying the control, including a terminal ACK.
func readControls(conn *websocket.Conn, b *service.Bridge, stream link.TurnReceipt, check bool) (link.TurnDelivery, bool) {
	expected := service.Operation{OpID: stream.OpID, Epoch: stream.Epoch}
	for {
		var body struct {
			link.TurnDelivery
			SteerID string                `json:"steerId"`
			Text    string                `json:"text"`
			Images  []service.PromptImage `json:"images"`
		}
		if conn.ReadJSON(&body) != nil || body.OpID != expected.OpID || body.Epoch != expected.Epoch {
			return link.TurnDelivery{}, false
		}
		if body.Op == link.TurnAck || check {
			return body.TurnDelivery, body.Op == link.TurnAck
		}
		switch body.Op {
		case "cancel":
			b.CancelPromptOp(expected)
		case "steer":
			go b.SteerTurn(expected, body.SteerID, body.Text, body.Images)
		default:
			return link.TurnDelivery{}, false
		}
	}
}
