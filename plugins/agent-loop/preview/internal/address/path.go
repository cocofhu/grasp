package address

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// Mount is the platform path for a registered port, without a trailing slash.
func Mount(sessionID string, port int) string {
	return "/preview/" + url.PathEscape(sessionID) + "/" + strconv.Itoa(port)
}

// Unmount splits a platform URL or its escaped path at the exact port boundary.
func Unmount(raw, sessionID string, port int) (Target, bool) {
	mount := Mount(sessionID, port)
	entry, ok := strings.CutPrefix(raw, mount)
	if !ok || !strings.HasPrefix(entry, "/") {
		return Target{}, false
	}
	return Target{Mount: mount, Entry: entry}, true
}

// Entry accepts an app-local path and optional raw query. Never resolve a URL
// reference against the platform: an authority or dot segment could escape the mount.
func Entry(raw string) (string, error) {
	if raw == "" {
		return "/", nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") ||
		strings.ContainsAny(raw, "#\\") || strings.ContainsAny(u.RawQuery, " \t") {
		return "", errors.New("preview path must start with / and contain only a path and optional query")
	}
	for segment := range strings.SplitSeq(u.EscapedPath(), "/") {
		decoded, _ := url.PathUnescape(segment)
		if decoded == "." || decoded == ".." {
			return "", errors.New("preview path cannot contain dot segments")
		}
	}
	return u.RequestURI(), nil
}
