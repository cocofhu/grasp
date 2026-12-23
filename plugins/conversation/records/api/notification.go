package api

import "time"

// TerminalSession is the account-scoped projection used by the inbox.
type TerminalSession struct {
	ID, Title, Status    string
	CreatedAt, UpdatedAt time.Time
	ClosedAt             *time.Time
}

type NotificationSource interface {
	TerminalSessions(user, sessionID string) ([]TerminalSession, error)
}
