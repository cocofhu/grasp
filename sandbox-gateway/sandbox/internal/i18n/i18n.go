// Package i18n holds the runtime's own words for the Agent a sandbox serves
// and for that Agent's user: prompt framing, tool descriptions and results,
// and the failures it reports. Grasp sets GRASP_AGENT_LANGUAGE at creation and
// updates it when the sandbox switches Agents. An unset value defaults to Chinese.
// Entries are fmt formats, the same verbs in every language.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

// EnvLanguage names the Agent's language: zh-CN or en.
const EnvLanguage = "GRASP_AGENT_LANGUAGE"

// Key names one catalog entry.
type Key string

// Language is the Agent's language: "en" or the default "zh-CN".
func Language() string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(os.Getenv(EnvLanguage))), "en") {
		return "en"
	}
	return "zh-CN"
}

// F is key's format in the Agent's language, for fmt.Errorf with %w.
func F(key Key) string {
	catalog := zh
	if Language() == "en" {
		catalog = en
	}
	if s, ok := catalog[key]; ok {
		return s
	}
	return string(key)
}

// All is key's text in every language, for recognizing text a sandbox of
// either language wrote.
func All(key Key) []string {
	return []string{zh[key], en[key]}
}

// T renders key in the Agent's language.
func T(key Key, args ...any) string {
	if len(args) == 0 {
		return F(key)
	}
	return fmt.Sprintf(F(key), args...)
}
