// Package statstime defines the local calendar shared by the stats endpoints.
package statstime

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
)

var ErrInvalidTimezone = apperr.New(http.StatusBadRequest, conversationcodes.StatsTimezoneInvalid, "invalid token-stats timezone", nil)

// ParseOffset distinguishes an absent offset from an explicit zero.
func ParseOffset(raw string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	mins, err := strconv.Atoi(raw)
	if err != nil {
		return nil, apperr.New(http.StatusBadRequest, conversationcodes.UTCOffsetInvalid, "invalid utcOffsetMinutes", nil)
	}
	return &mins, nil
}

// Location prefers an IANA timezone and falls back to minutes east of UTC.
func Location(iana string, offsetMinutes *int) (*time.Location, string, error) {
	iana = strings.TrimSpace(iana)
	if iana != "" {
		loc, err := time.LoadLocation(iana)
		if err == nil {
			return loc, iana, nil
		}
		if offsetMinutes == nil {
			return nil, "", fmt.Errorf("%w: %s", ErrInvalidTimezone, iana)
		}
	}
	if offsetMinutes == nil {
		return time.UTC, "UTC", nil
	}
	mins := *offsetMinutes
	if mins < -14*60 || mins > 14*60 {
		return nil, "", ErrInvalidTimezone
	}
	name := fmt.Sprintf("UTC%+d", mins)
	return time.FixedZone(name, mins*60), name, nil
}

func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}
