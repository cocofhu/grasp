package api

import sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"

// SessionPatch edits only the provided fields. The shape and color form a single choice.
type SessionPatch struct {
	Title  *string             `json:"title,omitempty"`
	Avatar *sessionavatar.Icon `json:"avatar,omitempty"`
}

type ContextChange struct {
	Admitted   bool
	TurnID     string
	Claim      string
	Text       string
	Pending    string
	NewContext bool
}

type ReferenceTarget struct {
	ID    string
	Title string
}
