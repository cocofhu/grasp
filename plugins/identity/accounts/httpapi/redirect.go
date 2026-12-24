package httpapi

import "strings"

// ValidateRedirect returns a same-origin path.
func ValidateRedirect(redirect string) string {
	if !strings.HasPrefix(redirect, "/") || strings.HasPrefix(redirect, "//") ||
		strings.ContainsRune(redirect, '\\') || strings.ContainsFunc(redirect, func(r rune) bool { return r <= 0x1f || r == 0x7f }) {
		return "/"
	}
	return redirect
}
