package repository

import "strings"

// RepoNameFromURL derives the default clone directory from a Git URL.
func RepoNameFromURL(raw string) string {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	if raw == "" {
		return ""
	}
	seg := raw
	if i := strings.LastIndexAny(seg, "/:"); i >= 0 {
		seg = seg[i+1:]
	}
	return strings.TrimSpace(strings.TrimSuffix(seg, ".git"))
}
