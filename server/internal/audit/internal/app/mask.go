package app

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
)

// MaxAuditPayloadBytes caps serialized payload size while keeping structure.
const MaxAuditPayloadBytes = 16 * 1024

var auditTokenUsageKeys = map[string]bool{
	"input_tokens": true, "output_tokens": true, "max_tokens": true, "total_tokens": true,
	"cached_tokens": true, "prompt_tokens": true, "completion_tokens": true,
	"reasoning_tokens": true, "token_count": true,
}

// Compact keys such as CLIENTSECRET and accesstoken have no separator.
// A trailing word boundary still distinguishes auth from author and authority.
var sensitiveAuditKey = regexp.MustCompile(`(?:password|passwd|secret|tokens?|api_?key|access_?key|private_?key|credentials?|authorization|auth|sandbox_?env)(?:_|$)`)

// valueScanParentKeys trigger extra string-value heuristics under high-risk parents
// (gate form / MCP arguments/result / free-text fields).
var valueScanParentKeys = map[string]bool{
	"form": true, "arguments": true, "args": true, "result": true,
	"content": true, "prompt": true, "text": true, "body": true,
	"message": true, "messages": true, "input": true, "inputs": true,
}

// MaskAuditPayload deeply redacts sensitive fields and truncates oversized trees.
func MaskAuditPayload(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := maskValue(in, 0, false).(map[string]any)
	raw, err := json.Marshal(out)
	if err != nil {
		return map[string]any{"_error": "payload marshal failed"}
	}
	if len(raw) <= MaxAuditPayloadBytes {
		return out
	}
	truncated := map[string]any{
		"_truncated": true,
		"_note":      "payload exceeded size cap; structure summarized",
		"keys":       slices.Sorted(maps.Keys(out)),
		"preview":    textutil.TruncateBytes(string(raw), MaxAuditPayloadBytes/4, "…"),
	}
	// Large tool arguments should not erase the small display descriptor.
	if summary, ok := out["mcpSummary"].(map[string]any); ok {
		if encoded, err := json.Marshal(summary); err == nil && len(encoded) <= MaxAuditPayloadBytes/4 {
			truncated["mcpSummary"] = summary
		}
	}
	return truncated
}

func maskValue(v any, depth int, scanValues bool) any {
	if depth > 12 {
		return "[max-depth]"
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if isSensitiveKey(k) {
				out[k] = textutil.SecretMask
				continue
			}
			childScan := scanValues || valueScanParentKeys[strings.ToLower(k)]
			out[k] = maskValue(val, depth+1, childScan)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = maskValue(val, depth+1, scanValues)
		}
		return out
	case string:
		s := t
		if scanValues {
			s = textutil.RedactSecrets(s)
		}
		return textutil.TruncateBytes(s, 4000, "…")
	default:
		return v
	}
}

func isSensitiveKey(key string) bool {
	normalized := normalizeAuditKey(key)
	return !auditTokenUsageKeys[normalized] && sensitiveAuditKey.MatchString(normalized)
}

// normalizeAuditKey splits delimiter-separated and camel-case keys into words.
// Uppercase acronyms stay together, so APIKey becomes api_key.
func normalizeAuditKey(key string) string {
	var words strings.Builder
	words.Grow(len(key))
	var previous rune
	for i, current := range key {
		if !unicode.IsLetter(current) && !unicode.IsDigit(current) {
			if previous != 0 {
				words.WriteByte('_')
			}
			previous = 0
			continue
		}
		if unicode.IsUpper(current) && previous != 0 {
			next, _ := utf8.DecodeRuneInString(key[i+utf8.RuneLen(current):])
			if unicode.IsLower(previous) || unicode.IsDigit(previous) || (unicode.IsUpper(previous) && unicode.IsLower(next)) {
				words.WriteByte('_')
			}
		}
		words.WriteRune(unicode.ToLower(current))
		previous = current
	}
	return strings.TrimSuffix(words.String(), "_")
}

// MaskSandboxEnvForAudit returns env entries with secret values replaced.
func MaskSandboxEnvForAudit(env []models.EnvEntry) []map[string]any {
	out := make([]map[string]any, 0, len(env))
	for _, e := range env {
		val := e.Value
		if e.Secret {
			val = textutil.SecretMask
		}
		out = append(out, map[string]any{
			"key": e.Key, "value": val, "secret": e.Secret,
		})
	}
	return out
}
