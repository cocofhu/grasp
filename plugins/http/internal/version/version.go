package version

import (
	"runtime/debug"
	"strings"
)

// commit is the VCS revision stamped at link time:
//
//	-ldflags "-X github.com/cocofhu/grasp/plugins/http/internal/version.commit=<sha>"
//
// Empty means "not injected"; Revision then falls back to BuildInfo vcs.revision.
var commit string

const shortLen = 7

// Revision prefers the link-time stamp and falls back to VCS metadata when blank.
func Revision() string {
	if raw := strings.TrimSpace(commit); raw != "" {
		return raw
	}
	return vcsRevision()
}

// Normalize trims, lowercases, and truncates a revision to 7 hex chars.
// Returns "" when the value is empty, shorter than 7 hex digits, or contains
// non-hex characters (after trim). Longer SHA strings are truncated, not padded.
func Normalize(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	for _, r := range s {
		if !isHex(r) {
			return ""
		}
	}
	if len(s) < shortLen {
		return ""
	}
	return s[:shortLen]
}

func isHex(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')
}

func vcsRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}
