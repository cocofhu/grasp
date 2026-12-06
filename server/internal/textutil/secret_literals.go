package textutil

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// minSecretLiteral keeps short values (a port, "admin") from masking ordinary text.
const minSecretLiteral = 8

type secretLiteral struct {
	value []byte
	mask  []byte
}

// SecretLiterals masks exact secret values registered by their owner. Each
// value is also matched in its JSON-escaped form, so multi-line secrets are
// found inside encoded frames.
type SecretLiterals struct {
	mu      sync.RWMutex
	byOwner map[string][]secretLiteral
	all     []secretLiteral
}

// AgentSecretLiterals holds the values of every Agent credential.
var AgentSecretLiterals = &SecretLiterals{}

// Set replaces the values registered for owner. label names the mask.
func (s *SecretLiterals) Set(owner, label string, values []string) {
	mask := []byte("[REDACTED:" + maskLabel(label) + "]")
	var lits []secretLiteral
	seen := map[string]bool{}
	for _, v := range values {
		for _, form := range literalForms(v) {
			if len(form) < minSecretLiteral || seen[form] {
				continue
			}
			seen[form] = true
			lits = append(lits, secretLiteral{value: []byte(form), mask: mask})
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byOwner == nil {
		s.byOwner = map[string][]secretLiteral{}
	}
	if len(lits) == 0 {
		delete(s.byOwner, owner)
	} else {
		s.byOwner[owner] = lits
	}
	s.rebuildLocked()
}

// Drop removes every value registered for owner.
func (s *SecretLiterals) Drop(owner string) { s.Set(owner, "", nil) }

func (s *SecretLiterals) rebuildLocked() {
	s.all = s.all[:0]
	for _, lits := range s.byOwner {
		s.all = append(s.all, lits...)
	}
	// Longer values first, so a value containing another is masked whole.
	sort.SliceStable(s.all, func(i, j int) bool { return len(s.all[i].value) > len(s.all[j].value) })
}

// RedactBytes masks registered values in b. It returns b itself when nothing matched.
func (s *SecretLiterals) RedactBytes(b []byte) []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, lit := range s.all {
		if bytes.Contains(b, lit.value) {
			b = bytes.ReplaceAll(b, lit.value, lit.mask)
		}
	}
	return b
}

// Redact masks registered values in text.
func (s *SecretLiterals) Redact(text string) string {
	s.mu.RLock()
	empty := len(s.all) == 0
	s.mu.RUnlock()
	if empty {
		return text
	}
	return string(s.RedactBytes([]byte(text)))
}

// literalForms returns the value, its JSON-escaped body, and each long line
// of a multi-line value (a key or file printed in part still masks).
func literalForms(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	forms := []string{v}
	if enc, err := json.Marshal(v); err == nil {
		forms = append(forms, string(enc[1:len(enc)-1]))
	}
	if strings.Contains(v, "\n") {
		for _, line := range strings.Split(v, "\n") {
			if line = strings.TrimSpace(line); len(line) >= 2*minSecretLiteral && !strings.HasPrefix(line, "-----") {
				forms = append(forms, line)
			}
		}
	}
	return forms
}

func maskLabel(label string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(label) {
		if r == '"' || r == '\\' || r == ']' || r < 0x20 {
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "credential"
	}
	return b.String()
}
