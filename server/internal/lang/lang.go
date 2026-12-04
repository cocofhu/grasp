// Package lang defines the languages supported by Agent sessions and workflows.
package lang

import "fmt"

type Tag string

const (
	ZH Tag = "zh-CN"
	EN Tag = "en"
)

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

// OrDefault resolves an unset language, including snapshots from older runs.
func OrDefault(t Tag) Tag {
	if t == "" {
		return ZH
	}
	return t
}

// Resolve picks the workflow override, then the Agent's configured language.
func Resolve(workflow, agent string) Tag {
	if workflow != "" {
		return Tag(workflow)
	}
	return OrDefault(Tag(agent))
}
