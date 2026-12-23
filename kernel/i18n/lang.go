// Package i18n renders a caller-owned catalog in a supported language.
package i18n

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type Tag string

const (
	ZH Tag = "zh-CN"
	EN Tag = "en"

	// Default is the fallback for a missing or unsupported Accept-Language header.
	Default = ZH
)

// Localized is a value that renders itself in a reader's language.
type Localized interface {
	Text(l Tag) string
}

// Message renders localized causes inside the text supplied by their wrappers.
// A wrapper may hide its cause's text, in which case its own message stands.
func Message(l Tag, err error) string {
	if t, ok := err.(Localized); ok {
		return t.Text(l)
	}
	message := err.Error()
	var localized interface {
		error
		Localized
	}
	if !errors.As(err, &localized) {
		return message
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		return joinedMessage(l, message, joined.Unwrap())
	}
	cause := errors.Unwrap(err)
	if cause == nil {
		// A custom As method can expose a localized cause without Unwrap.
		cause = localized
	}
	if raw := cause.Error(); raw != "" {
		if prefix, ok := strings.CutSuffix(message, raw); ok {
			return prefix + Message(l, cause)
		}
		return strings.Replace(message, raw, Message(l, cause), 1)
	}
	return message
}

// Match each printed cause once. Indexed %w operands may be printed in a
// different order from Unwrap(), and distinct causes may share the same text.
func joinedMessage(l Tag, message string, causes []error) string {
	remaining := slices.Clone(causes)
	var out strings.Builder
	for len(remaining) > 0 {
		index, offset, length := -1, len(message), 0
		for i, cause := range remaining {
			if cause == nil {
				continue
			}
			raw := cause.Error()
			if pos := strings.Index(message, raw); raw != "" && pos >= 0 && (pos < offset || (pos == offset && len(raw) > length)) {
				index, offset, length = i, pos, len(raw)
			}
		}
		if index < 0 {
			break
		}
		out.WriteString(message[:offset])
		out.WriteString(Message(l, remaining[index]))
		message = message[offset+length:]
		remaining = slices.Delete(remaining, index, index+1)
	}
	out.WriteString(message)
	return out.String()
}

// Supported lists every language, the default first.
var Supported = []Tag{ZH, EN}

// Parse accepts a supported language or an empty, unconfigured value.
func Parse(s string) (Tag, error) {
	switch t := Tag(s); t {
	case "", ZH, EN:
		return t, nil
	default:
		return "", fmt.Errorf("unsupported language %q (expected zh-CN or en)", s)
	}
}

// OrDefault selects the display language for a catalog lookup.
func OrDefault(t Tag) Tag {
	if slices.Contains(Supported, t) {
		return t
	}
	return Default
}

// FromAcceptLanguage picks the first supported language of an Accept-Language
// header, in the browser's order; none means the default.
func FromAcceptLanguage(header string) Tag {
	for _, part := range strings.Split(header, ",") {
		primary, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		primary, _, _ = strings.Cut(strings.ToLower(primary), "-")
		switch primaryLanguage(primary) {
		case primaryChinese:
			return ZH
		case primaryEnglish:
			return EN
		}
	}
	return Default
}

// primaryLanguage identifies supported primary subtags in Accept-Language.
//
//grasp:enum
type primaryLanguage string

const (
	primaryChinese primaryLanguage = "zh"
	primaryEnglish primaryLanguage = "en"
)

// BoundedMessage returns a localized error within a byte budget without
// splitting the final UTF-8 code point. Callers choose their storage limit.
func BoundedMessage(l Tag, err error, limit int) string {
	if err == nil || limit <= 0 {
		return ""
	}
	s := Message(l, err)
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
