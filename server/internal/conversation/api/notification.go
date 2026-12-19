package api

import "time"

// TerminalSession is the account-scoped projection used by the inbox.
type TerminalSession struct {
	ID, Title, Status    string
	CreatedAt, UpdatedAt time.Time
}

type NotificationSource interface {
	TerminalSessions(user string) ([]TerminalSession, error)
	HasTerminalSession(user, id string) (bool, error)
}
