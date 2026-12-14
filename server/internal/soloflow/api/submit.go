package api

// TurnWaiting reports admission to the queue and identifies the saved user
// message for callers that supplied a client message ID.
type TurnWaiting struct {
	Waiting   int    `json:"waiting"`
	UserMsgID string `json:"userMsgId,omitempty"`
}
