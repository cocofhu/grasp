package workspace

import (
	"strings"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/cocofhu/grasp/internal/workspace/api"
)

// SecretMask is the placeholder returned for secret values on read and accepted
// on write to mean "keep the previously stored plaintext".
const SecretMask = textutil.SecretMask

// UnknownModelDisplayNameMaxLen is the max rune length for UnknownModelDisplayName.
const UnknownModelDisplayNameMaxLen = 64

// NormalizeUnknownModelDisplayName trims input; empty / whitespace-only / equal to
// the unknown bucket key or its default label become "" (unset). Over-length rejects.
func NormalizeUnknownModelDisplayName(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || v == models.TokenUsageModelUnknown || v == models.TokenUsageModelUnknownDisplay {
		return "", nil
	}
	if utf8.RuneCountInString(v) > UnknownModelDisplayNameMaxLen {
		return "", api.ErrUnknownModelDisplayNameTooLong
	}
	return v, nil
}

// ResolveUnknownModelDisplayName returns the configured alias or the default display label.
func ResolveUnknownModelDisplayName(alias string) string {
	v := strings.TrimSpace(alias)
	if v == "" || v == models.TokenUsageModelUnknown || v == models.TokenUsageModelUnknownDisplay {
		return models.TokenUsageModelUnknownDisplay
	}
	return v
}

// IsConfiguredUnknownAlias reports whether alias is a real workspace override (not empty/default labels).
func IsConfiguredUnknownAlias(alias string) bool {
	v := strings.TrimSpace(alias)
	return v != "" && v != models.TokenUsageModelUnknown && v != models.TokenUsageModelUnknownDisplay
}
