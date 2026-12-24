package api

import "gorm.io/gorm/clause"

// NotificationSource supplies a scoped, composable relation for the inbox.
// The relation exposes id, title, status, created_at, updated_at, closed_at
// and the effective finished_at used for both ordering and read markers.
type NotificationSource interface {
	TerminalSessions(user, sessionID string) clause.Expression
}
