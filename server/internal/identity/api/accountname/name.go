// Package accountname defines the Identity account name format.
package accountname

import (
	"regexp"
	"strings"
)

var pattern = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)

func Normalize(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func Valid(username string) bool {
	return pattern.MatchString(username)
}
