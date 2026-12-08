package api

import "time"

// NotificationRun contains the fields used by the terminal-run notification inbox.
type NotificationRun struct {
	ID           string
	Status       string
	Title        string
	WorkflowName string
	StartedAt    time.Time
	CreatedAt    time.Time
	DurationSec  int
}

// NotificationRunReader provides completed and failed runs to notifications.
type NotificationRunReader interface {
	TerminalRunsForNotifications() []NotificationRun
}
