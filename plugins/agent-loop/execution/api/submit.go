package api

// TurnWaiting identifies the accepted turn, including on a request replay.
type TurnWaiting struct {
	Waiting   int    `json:"waiting"`
	UserMsgID string `json:"userMsgId"`
}

// ReceiptState is the outcome of a lookup by the client-provided request ID.
//
//grasp:enum
type ReceiptState string

const (
	ReceiptUnknown  ReceiptState = "unknown"
	ReceiptAccepted ReceiptState = "accepted"
	ReceiptAbsent   ReceiptState = "absent"
)

type Receipt struct {
	State     ReceiptState `json:"state"`
	UserMsgID string       `json:"userMsgId,omitempty"`
}
