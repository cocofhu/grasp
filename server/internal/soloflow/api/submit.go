package api

// TurnAdmission identifies which component accepted a message. Neither
// admission stage proves that an Agent has been invoked.
//
//grasp:enum
type TurnAdmission string

const (
	AdmissionQueue     TurnAdmission = "queue"
	AdmissionScheduler TurnAdmission = "scheduler"
)

// TurnWaiting preserves the legacy response when no correlation ID was supplied.
type TurnWaiting struct {
	Admission TurnAdmission `json:"admission,omitempty"`
	Waiting   int           `json:"waiting"`
	UserMsgID string        `json:"userMsgId,omitempty"`
}
