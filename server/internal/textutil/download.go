package textutil

import (
	"strings"
	"unicode"
)

// SanitizeDownloadFilename mirrors web/src/lib/workflowIO.ts sanitizeFilename
// (ASCII word chars, CJK unified, hyphen, space) without the .json suffix;
// unsafe separators become '_'. Empty input yields "".
func SanitizeDownloadFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '_' || r == '-' || r == ' ':
			b.WriteRune(r)
		case unicode.Is(unicode.Han, r):
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return strings.TrimSpace(b.String())
}
