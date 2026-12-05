// Package lang defines the languages supported by Agent sessions and workflows.
package lang

import (
	"fmt"
	"slices"
	"strings"
)

type Tag string

const (
	ZH Tag = "zh-CN"
	EN Tag = "en"

	// Default is the language of text no Agent or workflow configures.
	Default = ZH
)

// Localized is a value that renders itself in a reader's language.
type Localized interface {
	Text(l Tag) string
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

// OrDefault resolves an unset language, including snapshots from older runs,
// and an unsupported one, such as a hand-edited agent.json, to the default.
func OrDefault(t Tag) Tag {
	if slices.Contains(Supported, t) {
		return t
	}
	return Default
}

// Resolve picks the workflow override, then the Agent's configured language.
func Resolve(workflow, agent string) Tag {
	if t := Tag(workflow); slices.Contains(Supported, t) {
		return t
	}
	return OrDefault(Tag(agent))
}

// FromAcceptLanguage picks the first supported language of an Accept-Language
// header, in the browser's order; none means the default.
func FromAcceptLanguage(header string) Tag {
	for _, part := range strings.Split(header, ",") {
		primary, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		primary, _, _ = strings.Cut(strings.ToLower(primary), "-")
		switch primary {
		case "zh":
			return ZH
		case "en":
			return EN
		}
	}
	return Default
}
