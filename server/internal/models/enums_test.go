package models

import (
	"slices"
	"testing"
)

func TestRunStatus(t *testing.T) {
	for _, tc := range []struct {
		status   RunStatus
		valid    bool
		terminal bool
		active   bool
	}{
		{status: ""},
		{status: "queued", valid: true},
		{status: "running", valid: true, active: true},
		{status: "waiting_human", valid: true, active: true},
		{status: "completed", valid: true, terminal: true},
		{status: "failed", valid: true, terminal: true},
		{status: "cancelled", valid: true, terminal: true},
		{status: "bogus"},
	} {
		if got := tc.status.Valid(); got != tc.valid {
			t.Errorf("%q.Valid() = %t, want %t", tc.status, got, tc.valid)
		}
		if got := tc.status.IsTerminal(); got != tc.terminal {
			t.Errorf("%q.IsTerminal() = %t, want %t", tc.status, got, tc.terminal)
		}
		if got := tc.status.IsActive(); got != tc.active {
			t.Errorf("%q.IsActive() = %t, want %t", tc.status, got, tc.active)
		}
		if got := slices.Contains(TerminalRunStatuses(), tc.status); got != tc.terminal {
			t.Errorf("TerminalRunStatuses() contains %q = %t, want %t", tc.status, got, tc.terminal)
		}
	}
}

func TestNodeRunStatus(t *testing.T) {
	for _, tc := range []struct {
		status   NodeRunStatus
		valid    bool
		terminal bool
		active   bool
	}{
		{status: ""},
		{status: "pending", valid: true},
		{status: "running", valid: true, active: true},
		{status: "waiting_human", valid: true, active: true},
		{status: "completed", valid: true, terminal: true},
		{status: "failed", valid: true, terminal: true},
		{status: "cancelled", valid: true, terminal: true},
		{status: "skipped", valid: true, terminal: true},
		{status: "paused"},
		{status: "interrupted"},
		{status: "bogus"},
	} {
		if got := tc.status.Valid(); got != tc.valid {
			t.Errorf("%q.Valid() = %t, want %t", tc.status, got, tc.valid)
		}
		if got := tc.status.IsTerminal(); got != tc.terminal {
			t.Errorf("%q.IsTerminal() = %t, want %t", tc.status, got, tc.terminal)
		}
		if got := tc.status.IsActive(); got != tc.active {
			t.Errorf("%q.IsActive() = %t, want %t", tc.status, got, tc.active)
		}
	}
}
