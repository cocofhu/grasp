package audit

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
)

// MaxAuditPayloadBytes caps serialized payload size while keeping structure.
const MaxAuditPayloadBytes = 16 * 1024

// sensitiveKeyHints are case-insensitive substrings that mark secret-like keys.
var sensitiveKeyHints = []string{
	"password", "passwd", "secret", "token", "apikey", "api_key",
	"access_key", "private_key", "credential", "authorization", "auth",
	"sandboxenv", "app_secret", "appsecret",
}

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
		"keys":       mapKeys(out),
		"preview":    string(raw[:MaxAuditPayloadBytes/4]) + "…",
	}
	// Large tool arguments should not erase the small display descriptor.
	if summary, ok := out["mcpSummary"].(map[string]any); ok {
		if encoded, err := json.Marshal(summary); err == nil && len(encoded) <= MaxAuditPayloadBytes/4 {
			truncated["mcpSummary"] = summary
		}
	}
	return truncated
}

func mapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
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
		if len(s) > 4000 {
			return s[:4000] + "…"
		}
		return s
	default:
		return v
	}
}

func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	for _, h := range sensitiveKeyHints {
		if strings.Contains(k, h) {
			return true
		}
	}
	return false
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
