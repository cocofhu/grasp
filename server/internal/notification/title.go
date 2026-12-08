package notification

import (
	"regexp"
	"strings"
)

// Progress / in-progress wording that must not appear as notification titles.
var noisyNotificationTitle = regexp.MustCompile(
	`(?i)运行中|排队中?|等待人工|等待中|(?:^|[\s·\-_/，,])(queued|running|waiting)(?:[\s·\-_/，,]|$)|waiting[_ ]human|in\s*progress`,
)

// isNoisyNotificationTitle reports progress-noise wording that must not be shown.
func isNoisyNotificationTitle(title string) bool {
	s := strings.TrimSpace(title)
	if s == "" {
		return false
	}
	return noisyNotificationTitle.MatchString(s)
}
