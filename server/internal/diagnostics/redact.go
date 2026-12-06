// Package diagnostics contains the diagnostic archive's data boundary.
package diagnostics

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/textutil"
)

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`(?i)\b(?:Bearer|Basic)\s+[a-z0-9._~+/=-]+`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	regexp.MustCompile(`\b(?:gh[ousr]_[A-Za-z0-9]{20,}|glpat-[A-Za-z0-9_-]{20,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[0-9A-Za-z_-]{35})\b`),
}

var secretFields = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`),
	regexp.MustCompile(`(?im)^(\s*(?:authorization|proxy-authorization|cookie|set-cookie|x-api-key|x-auth-token|x-goog-api-key)\s*:\s*).+$`),
	regexp.MustCompile(`(?i)([?&](?:token|access_token|refresh_token|api_key|apikey|key|sig|signature|code|x-amz-[a-z-]+)=)[^&\s"'#]+`),
	regexp.MustCompile(`(?i)\b([a-z0-9_-]*(?:token|secret|password|passwd|api[_-]?key|private[_-]?key|credential)["']?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;&"'}]+)`),
}

var diagnosticID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+-]{0,190}$`)
var embeddedData = regexp.MustCompile(`(?i)\bdata:[^,\s]+;base64,[A-Za-z0-9+/_=-]+`)

func ID(value string) string {
	if diagnosticID.MatchString(value) && (Redactor{}).Text(value) == value {
		return value
	}
	return ""
}

// Token usage fields in ACP and MCP payloads are measurements. A plural
// credential field such as access_tokens still needs the usual secret mask.
func SensitiveKey(key string) bool {
	key = strings.ReplaceAll(strings.ToLower(key), "-", "_")
	for _, suffix := range []string{"_max_tokens", "_max_input_tokens", "_max_output_tokens", "_max_completion_tokens", "_max_thinking_tokens", "_max_reasoning_tokens"} {
		if strings.HasSuffix(key, suffix) {
			return false
		}
	}
	name := strings.ReplaceAll(key, "_", "")
	switch strings.TrimSuffix(name, "details") {
	case "inputtokens", "outputtokens", "prompttokens", "completiontokens", "totaltokens",
		"maxtokens", "maxinputtokens", "maxoutputtokens", "maxcompletiontokens", "maxthinkingtokens", "maxreasoningtokens",
		"cachedtokens", "cachereadtokens", "cachewritetokens", "reasoningtokens", "thinkingtokens",
		"cachereadinputtokens", "cachecreationinputtokens", "tokencount", "prompttokencount", "candidatestokencount", "totaltokencount":
		return false
	}
	for _, term := range []string{"token", "secret", "password", "passwd", "apikey", "api_key", "credential", "cookie", "authorization", "private_key", "signature"} {
		if strings.Contains(key, term) {
			return true
		}
	}
	return false
}

// MinKnownValueBytes avoids replacing short literals throughout unrelated text.
const MinKnownValueBytes = 8

// Redactor holds only values associated with the current live sandbox.
// The reusable archive never stores these values.
type Redactor struct{ known *strings.Replacer }

func NewRedactor(values []string) Redactor {
	unique := make(map[string]bool)
	var items []string
	for _, value := range values {
		if len(value) >= MinKnownValueBytes && !unique[value] {
			items = append(items, value)
			unique[value] = true
		}
	}
	sort.Slice(items, func(i, j int) bool { return len(items[i]) > len(items[j]) })
	var pairs []string
	for _, item := range items {
		pairs = append(pairs, item, textutil.SecretMask)
	}
	if len(pairs) == 0 {
		return Redactor{}
	}
	return Redactor{known: strings.NewReplacer(pairs...)}
}

func (r Redactor) Text(text string) string {
	if r.known != nil {
		text = r.known.Replace(text)
	}
	text = textutil.RedactSecrets(text)
	text = embeddedData.ReplaceAllString(text, "[attachment omitted]")
	for _, pattern := range secretPatterns {
		text = pattern.ReplaceAllString(text, textutil.SecretMask)
	}
	for _, pattern := range secretFields {
		text = pattern.ReplaceAllString(text, "${1}"+textutil.SecretMask)
	}
	return text
}

func (r Redactor) JSON(raw json.RawMessage) json.RawMessage {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	data, _ := json.Marshal(r.value(value, 0))
	return data
}

func (r Redactor) value(value any, depth int) any {
	if depth == 20 {
		return nil
	}
	switch value := value.(type) {
	case string:
		if strings.HasPrefix(value, "data:") {
			return "[attachment omitted]"
		}
		return r.Text(value)
	case []any:
		for i := range value {
			value[i] = r.value(value[i], depth+1)
		}
		return value
	case map[string]any:
		if kind, ok := value["type"].(string); ok {
			switch strings.ToLower(kind) {
			case "image", "audio", "video", "binary", "image_url":
				return "[attachment omitted]"
			}
		}
		clean := make(map[string]any, len(value))
		for k, field := range value {
			switch {
			case SensitiveKey(k):
				clean[r.Text(k)] = textutil.SecretMask
			case strings.Contains(strings.ToLower(k), "image") || strings.EqualFold(k, "base64") || strings.EqualFold(k, "blob") || strings.EqualFold(k, "attachments"):
				continue
			default:
				clean[r.Text(k)] = r.value(field, depth+1)
			}
		}
		return clean
	default:
		return value
	}
}
