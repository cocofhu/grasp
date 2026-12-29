package turn

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reject sensitive candidates before truncation. A partial credential is
// still unsuitable for sidebars, notifications and session search.
var privateTitle = regexp.MustCompile(`(?i)(?:\b(?:sk-|gh[pousr]_|github_pat_|glpat-|xox[baprs]-|AKIA|ASIA|AIza)[\w-]{8,}|\bBearer\s+\S+|-----BEGIN .*PRIVATE KEY-----|://\S+:\S+@|\b(?:api[_ -]?key|password|passwd|secret|token)["']?\s*[:=])`)

func automaticTitle(text string, firstSentence bool) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if line == "" || privateTitle.MatchString(line) || strings.ContainsRune(line, 0) {
		return ""
	}
	line = strings.Join(strings.Fields(line), " ")
	const limit = 60
	runes := []rune(line)
	for i, r := range runes {
		if firstSentence && (strings.ContainsRune("。！？", r) ||
			(strings.ContainsRune(".!?", r) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])))) {
			return string(runes[:i+1])
		}
		if i == limit-1 && len(runes) > limit {
			return strings.TrimSpace(string(runes[:i])) + "…"
		}
	}
	return line
}

// Provider defaults are display placeholders, never a supplied subject.
const (
	openCodeDefaultTitle = "grasp"
	untitledSession      = "untitled"
)

// FirstTitle takes only the published user text, before any prompt expansion.
func FirstTitle(text string) string {
	return automaticTitle(text, true)
}

// TitleContext separates published text from material added for the Agent.
// Current can be a first sentence from an earlier turn.
type TitleContext struct {
	Current string
	Text    string
	Prompt  string
}

// NativeTitle selects the first usable name in event order. A copied
// reference or restored history must never become a discovery title.
func (c TitleContext) NativeTitle(candidates []string) string {
	if len(candidates) == 0 {
		return ""
	}
	saved, input := titleKey(c.Current), titleKey(c.Text)
	expanded := ""
	if c.Prompt != c.Text {
		expanded = titleKey(c.Prompt)
	}
	for _, raw := range candidates {
		title := automaticTitle(raw, false)
		key := titleKey(title)
		switch key {
		case "", openCodeDefaultTitle, untitledSession, "new session", "new chat", "new conversation":
			continue
		}
		if strings.HasPrefix(expanded, key) || echoesTitle(title, key, saved) || echoesTitle(title, key, input) {
			continue
		}
		return title
	}
	return ""
}

// Compare normalized strings only. Retain the original spelling for display.
func titleKey(text string) string {
	return strings.TrimRight(strings.ToLower(strings.Join(strings.Fields(text), " ")), " .。!?！？…")
}

// A complete topic at the start of a request can be a valid short name.
// Reject full sentences, explicit truncation and cuts inside a word.
func echoesTitle(title, key, source string) bool {
	if source == "" {
		return false
	}
	if strings.HasPrefix(key, source) {
		return key == source || titleKey(FirstTitle(title)) == source
	}
	rest, prefix := strings.CutPrefix(source, key)
	if !prefix {
		return false
	}
	next, _ := utf8.DecodeRuneInString(rest)
	return strings.HasSuffix(title, "…") || strings.HasSuffix(title, "...") ||
		!(unicode.IsSpace(next) || unicode.Is(unicode.Han, next))
}
