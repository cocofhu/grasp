// Package membership defines the installation-local project roster.
package membership

import "time"

//grasp:enum
type Role string

const (
	NoGrant   Role = ""
	Owner     Role = "owner"
	Admin     Role = "admin"
	Developer Role = "developer"
	Viewer    Role = "viewer"
)

type Member struct {
	Username string    `json:"username"`
	Role     Role      `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

type Roster struct {
	Revision int64    `json:"revision"`
	Actor    string   `json:"actor"`
	Role     Role     `json:"role"`
	Members  []Member `json:"members"`
}
type Change struct {
	Username string `json:"username"`
	Revision int64  `json:"revision"`
	Role     Role   `json:"role,omitempty"`
	Remove   bool   `json:"remove,omitempty"`
}
