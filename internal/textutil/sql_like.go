package textutil

import "strings"

// EscapeLikePattern quotes a literal search term for LIKE with backslash ESCAPE.
func EscapeLikePattern(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	return strings.ReplaceAll(value, `_`, `\_`)
}
