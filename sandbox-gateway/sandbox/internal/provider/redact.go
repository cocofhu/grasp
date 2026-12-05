package provider

import (
	"regexp"
	"strings"
)

var (
	diagnosticUsage      = regexp.MustCompile(`(?:^|_)(?:max(?:_(?:input|output|completion|thinking|reasoning))?|input|output|prompt|completion|total|reasoning|cached|cache_read|cache_write)_tokens$`)
	diagnosticAuth       = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization["']?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\r\n,;}]+)`)
	diagnosticCredential = regexp.MustCompile(`(?i)\b([a-z0-9_-]*(?:api[_-]?key|token|password|passwd|secret|credential)["']?\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;&"'}]+)`)
	diagnosticBearer     = regexp.MustCompile(`(?i)\b(?:Bearer|Basic)\s+[a-z0-9._~+/=-]+`)
	diagnosticUserInfo   = regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`)
	diagnosticCookie     = regexp.MustCompile(`(?i)\b((?:set-)?cookie["']?\s*:\s*).+`)
	diagnosticParameter  = regexp.MustCompile(`(?i)([?&](?:token|access_token|api_key|key|signature|x-amz-[a-z-]+)=)[^&\s"']+`)
	diagnosticKeyBlock   = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
	diagnosticToken      = regexp.MustCompile(`\b(?:eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|gh[ousrp]_[A-Za-z0-9]{20,}|glpat-[A-Za-z0-9_-]{20,}|(?:AKIA|ASIA)[A-Z0-9]{16})\b`)
)

// RedactDiagnostic hides credentials in CLI diagnostics (stderr may include
// HTTP debug output) while keeping the failure readable. env is the agent's
// environment after auth normalization, so native credential variables are
// present even when the caller used an agent-independent name.
func RedactDiagnostic(text string, env []string) string {
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || len(value) < 8 {
			continue
		}
		name = strings.ToLower(name)
		// Model limits can also be long strings of digits.
		if diagnosticUsage.MatchString(name) {
			continue
		}
		for _, hint := range []string{"api_key", "apikey", "token", "secret", "password", "passwd", "credential", "authorization", "cookie", "private_key"} {
			if strings.Contains(name, hint) {
				text = strings.ReplaceAll(text, value, "[redacted]")
				break
			}
		}
	}
	text = diagnosticAuth.ReplaceAllString(text, "${1}[redacted]")
	text = diagnosticCredential.ReplaceAllString(text, "${1}[redacted]")
	text = diagnosticBearer.ReplaceAllString(text, "[redacted]")
	text = diagnosticKeyBlock.ReplaceAllString(text, "[redacted]")
	text = diagnosticToken.ReplaceAllString(text, "[redacted]")
	text = diagnosticCookie.ReplaceAllString(text, "${1}[redacted]")
	text = diagnosticParameter.ReplaceAllString(text, "${1}[redacted]")
	return diagnosticUserInfo.ReplaceAllString(text, "${1}[redacted]@")
}
