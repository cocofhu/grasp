package models

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"gorm.io/gorm"
)

// Run priority levels (stored as ordered integers for claim sorting).
const (
	PriorityLow    = 1
	PriorityNormal = 2
	PriorityHigh   = 3
)

// ParsePriorityLabel maps a string label to the stored integer.
// Empty string defaults to normal. Unknown values return an error.
func ParsePriorityLabel(s string) (int, error) {
	switch PriorityLabel(strings.ToLower(strings.TrimSpace(s))) {
	case PriorityLabelUnset, PriorityLabelNormal:
		return PriorityNormal, nil
	case PriorityLabelHigh:
		return PriorityHigh, nil
	case PriorityLabelLow:
		return PriorityLow, nil
	default:
		return 0, apperr.New(http.StatusBadRequest, apperr.RunPriorityInvalid, fmt.Sprintf("invalid priority %q (want high|normal|low)", s), nil)
	}
}

// PriorityLabelOf maps a stored integer to the API string label.
// Unknown values map to normal.
func PriorityLabelOf(p int) PriorityLabel {
	switch p {
	case PriorityHigh:
		return PriorityLabelHigh
	case PriorityLow:
		return PriorityLabelLow
	default:
		return PriorityLabelNormal
	}
}

// ValidPriorityInt reports whether p is one of the three defined levels.
func ValidPriorityInt(p int) bool {
	return p == PriorityLow || p == PriorityNormal || p == PriorityHigh
}

// gormDialectMySQL is the GORM dialector name of MySQL.
const gormDialectMySQL = "mysql"

// BeforeCreate ensures Priority defaults to normal when unset (Go zero value).
// A queued run has no start time yet. MySQL's default strict mode rejects the
// zero DATETIME, so MySQL stores NULL instead; it reads back as the zero time.
func (r *Run) BeforeCreate(tx *gorm.DB) error {
	if r.Priority == 0 {
		r.Priority = PriorityNormal
	}
	if r.StartedAt.IsZero() && tx.Dialector.Name() == gormDialectMySQL {
		tx.Statement.Omits = append(tx.Statement.Omits, "StartedAt")
	}
	return nil
}
