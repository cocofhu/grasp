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
	// Persist distinct grant values so upgrades never grant execution to
	// existing members. These are not valid role names on the wire.
	ExecutingAdmin     Role = "admin+run"
	ExecutingDeveloper Role = "developer+run"
)

func (r Role) Executable() bool {
	return r == ExecutingAdmin || r == ExecutingDeveloper
}

func (r Role) Base() Role {
	switch r {
	case ExecutingAdmin:
		return Admin
	case ExecutingDeveloper:
		return Developer
	}
	return r
}

type Member struct {
	Username  string    `json:"username"`
	Role      Role      `json:"role"`
	Execution bool      `json:"execution,omitempty"`
	JoinedAt  time.Time `json:"joinedAt"`
}

type Roster struct {
	Revision int64    `json:"revision"`
	Actor    string   `json:"actor"`
	Role     Role     `json:"role"`
	Members  []Member `json:"members"`
}
type Change struct {
	Username  string `json:"username"`
	Revision  int64  `json:"revision"`
	Role      Role   `json:"role,omitempty"`
	Execution bool   `json:"execution,omitempty"`
	Remove    bool   `json:"remove,omitempty"`
	CheckOnly bool   `json:"checkOnly,omitempty"`
}

func (c Change) Grant() Role {
	if c.Execution {
		switch c.Role {
		case Admin:
			return ExecutingAdmin
		case Developer:
			return ExecutingDeveloper
		}
	}
	return c.Role
}
