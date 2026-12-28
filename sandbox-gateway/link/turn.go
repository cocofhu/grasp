package link

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"net"
	"net/http"
)

// Turn operations are stable across database leases, Runner connections and
// lost upgrades. The input is the committed user message ID, never the text.
func TurnOperation(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("grasp/turn/" + id))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
}

func IsTurnOperation(id string) bool { return len(id) == 52 && validID(id) }

const (
	TurnStartPath   = "/api/turn/start"
	TurnObservePath = "/api/turn/observe"
	TurnStart       = "turn/start"
	TurnAccepted    = "turn/accepted"
	TurnRetired     = "turn/retired"
	TurnConfirm     = "turn/confirm"
	TurnAck         = "turn/ack"
	TurnReleased    = "turn/released"
)

// TurnReceipt is emitted by the selected worker after admission or after
// atomically fencing a start that did not reach this worker.
type TurnReceipt struct {
	Op         string `json:"op"`
	OpID       string `json:"opId"`
	Epoch      int64  `json:"epoch"`
	ChatID     string `json:"chatId"`
	Generation string `json:"generation"`
	After      int    `json:"after"`
}

// TurnDelivery is separate from admission. The reply and source position
// identify the committed result. The stream fence may change on takeover.
type TurnDelivery struct {
	Op         string `json:"op"`
	OpID       string `json:"opId"`
	Epoch      int64  `json:"epoch"`
	ChatID     string `json:"chatId"`
	Generation string `json:"generation"`
	Position   int    `json:"turnSeq"`
	ReplyID    string `json:"replyId,omitempty"`
}

// DialTurn reuses the one-hop upgrade but supplies the business operation.
// A successful dial alone is never a receipt.
func DialTurn(ctx context.Context, transport *http.Transport, url, key, binding, operation string) (net.Conn, error) {
	if !IsTurnOperation(operation) {
		return nil, ErrService
	}
	return dial(ctx, transport, url, key, binding, OpenRequest{Target: Target{Service: Turn}, Operation: operation}, "", "")
}
