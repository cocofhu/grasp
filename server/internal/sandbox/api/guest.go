package api

// GuestTarget carries the identity and ownership of an authorized preview sandbox.
type GuestTarget struct {
	ID       uint
	Profile  string
	Solo     bool
	RunID    string
	NodeID   string
	ThreadID string
}
