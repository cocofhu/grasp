package gateway

import (
	"encoding/json"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

func ActionFrame(raw json.RawMessage, op string) (turn.Action, json.RawMessage) {
	return acp.ActionFrame(raw, op)
}

func ActionStart(op string, call turn.Action, source json.RawMessage) json.RawMessage {
	return acp.ActionStart(op, call, source)
}

func ActionReceiptAt(op string, first, notification json.RawMessage) json.RawMessage {
	return acp.ActionReceiptAt(op, first, notification)
}
