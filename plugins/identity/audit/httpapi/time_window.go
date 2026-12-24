package httpapi

import (
	"strings"
	"time"
)

// auditTimeWindow selects a preset for the audit list time filter.
//
//grasp:enum
type auditTimeWindow string

const (
	auditTimeWindow24h auditTimeWindow = "24h"
	auditTimeWindow7d  auditTimeWindow = "7d"
	auditTimeWindow30d auditTimeWindow = "30d"
	auditTimeWindowAll auditTimeWindow = "all"
)

// timeWindow returns the bounds for an audit time preset.
func timeWindow(raw string) (from *time.Time, to *time.Time) {
	now := time.Now()
	switch strings.TrimSpace(raw) {
	case "", string(auditTimeWindow24h):
		t := now.Add(-24 * time.Hour)
		return &t, nil
	case string(auditTimeWindow7d):
		t := now.Add(-7 * 24 * time.Hour)
		return &t, nil
	case string(auditTimeWindow30d):
		t := now.Add(-30 * 24 * time.Hour)
		return &t, nil
	case string(auditTimeWindowAll):
		return nil, nil
	default:
		t := now.Add(-24 * time.Hour)
		return &t, nil
	}
}
