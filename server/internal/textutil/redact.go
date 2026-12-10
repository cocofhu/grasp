package textutil

import (
	"regexp"
	"strings"
)

// SecretMask replaces a redacted secret value.
const SecretMask = "****"

// Apply rules for entire credentials before masking individual values embedded
// in them. Replacements retain only the surrounding field or connection syntax.
var secretValueRules = []struct {
	hint        string
	pattern     *regexp.Regexp
	replacement string
}{
	{"private key-----", regexp.MustCompile(`(?s)-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----.*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----`), SecretMask},
	{"bearer", regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9_.=+-]{16,}`), SecretMask},
	{"eyj", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+)?`), SecretMask},
	{"://", regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^\s/:@?#<>"'\\]+:)[^\s/@?#<>"'\\]+(@[^\s/?#<>"'\\]+)`), "${1}" + SecretMask + "${2}"},
	{"sk-", regexp.MustCompile(`(?i)\bsk-[A-Za-z0-9_-]{16,}`), SecretMask},
	{"ghp_", regexp.MustCompile(`(?i)\bghp_[A-Za-z0-9]{20,}\b`), SecretMask},
	{"github_pat_", regexp.MustCompile(`(?i)\bgithub_pat_[A-Za-z0-9_]{20,}\b`), SecretMask},
	{"xox", regexp.MustCompile(`(?i)\bxox[baprs]-[A-Za-z0-9-]{10,}`), SecretMask},
	{"ia", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), SecretMask},
	{"aiza", regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}`), SecretMask},
	{"glpat-", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), SecretMask},
	{"k_", regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`), SecretMask},
}

var secretAssignment = regexp.MustCompile(`(?i)\b((?:api[_-]?key|password|passwd|secret|token)\s*[:=]\s*)[^\s"'\\]{6,}`)

// RedactSecrets masks token / key / password shapes embedded in s.
func RedactSecrets(s string) string {
	folded := strings.ToLower(s)
	for _, rule := range secretValueRules {
		if strings.Contains(folded, rule.hint) {
			s = rule.pattern.ReplaceAllString(s, rule.replacement)
		}
	}
	if strings.ContainsAny(s, ":=") {
		s = secretAssignment.ReplaceAllString(s, "${1}"+SecretMask)
	}
	return s
}
