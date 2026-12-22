// Package i18n contains the English prompt and diagnostic catalog for the runtime.
package i18n

import "fmt"

// Key identifies a runtime string.
type Key string

// F returns the raw format, including any verbs used by fmt.Errorf.
func F(key Key) string {
	if s, ok := en[key]; ok {
		return s
	}
	return string(key)
}

// T renders a runtime message.
func T(key Key, args ...any) string {
	if len(args) == 0 {
		return F(key)
	}
	return fmt.Sprintf(F(key), args...)
}
