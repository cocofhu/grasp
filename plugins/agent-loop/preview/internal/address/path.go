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
	if !ok || entry == "" {
		return Target{}, false
	}
	entry, err := Entry(entry)
	if err != nil {
		return Target{}, false
	}
	return Target{Mount: mount, Entry: entry}, true
}

// A browser can treat either a slash or a backslash after the leading slash
// as the start of an authority. Check both the original and decoded path.
func appPath(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.HasPrefix(path, `/\`)
}

// Entry accepts an app-local path and optional raw query. Never resolve a URL
// reference against the platform: an authority or dot segment could escape the mount.
func Entry(raw string) (string, error) {
	if raw == "" {
		return "/", nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || !appPath(raw) || !appPath(u.Path) ||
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
