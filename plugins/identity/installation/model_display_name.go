package installation

import (
	"strings"
	"unicode/utf8"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

// UnknownModelDisplayNameMaxLen is the max rune length for UnknownModelDisplayName.
const UnknownModelDisplayNameMaxLen = 64

// NormalizeUnknownModelDisplayName trims input; empty / whitespace-only / equal to
// the unknown bucket key become "" (unset). Over-length rejects.
func NormalizeUnknownModelDisplayName(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || v == tokens.TokenUsageModelUnknown {
		return "", nil
	}
	if utf8.RuneCountInString(v) > UnknownModelDisplayNameMaxLen {
		return "", api.ErrUnknownModelDisplayNameTooLong
	}
	return v, nil
}
