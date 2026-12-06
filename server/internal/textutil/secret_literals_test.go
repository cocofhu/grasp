package textutil

import (
	"encoding/json"
	"testing"
)

func TestSecretLiterals(t *testing.T) {
	s := &SecretLiterals{}
	if got := s.Redact("nothing registered"); got != "nothing registered" {
		t.Fatal(got)
	}
	const header = "-----sample file header-----"
	const firstLine = "first sample configuration value"
	const secondLine = "second sample configuration value"
	const file = header + "\n" + firstLine + "\n" + secondLine + "\n-----sample file footer-----"
	s.Set("cred-a", `Prod "box"]`, []string{"short", "hunter2-password", file})
	s.Set("cred-b", "API", []string{"hunter2-password-longer"})

	if got := s.Redact("pw=hunter2-password-longer and hunter2-password, short"); got != "pw=[REDACTED:API] and [REDACTED:Prod box], short" {
		t.Fatalf("got %q", got)
	}
	frame, _ := json.Marshal(map[string]string{"text": "cat file\n" + file})
	var decoded struct{ Text string }
	if err := json.Unmarshal(s.RedactBytes(frame), &decoded); err != nil || decoded.Text != "cat file\n[REDACTED:Prod box]" {
		t.Fatalf("redacted frame: text=%q err=%v", decoded.Text, err)
	}
	if got := s.Redact("partial " + secondLine + " line"); got != "partial [REDACTED:Prod box] line" {
		t.Fatalf("redacted line = %q", got)
	}
	if got := s.Redact(header); got != header {
		t.Fatalf("file delimiter masked: %q", got)
	}
	s.Drop("cred-a")
	if got := s.Redact("hunter2-password"); got != "hunter2-password" {
		t.Fatalf("dropped value still masked: %q", got)
	}
	s.Set("cred-c", "", []string{"  ", "abcdefgh-ijk"})
	if got := s.Redact("abcdefgh-ijk"); got != "[REDACTED:credential]" {
		t.Fatalf("got %q", got)
	}
}

func TestRedactSecretsUsesAgentLiterals(t *testing.T) {
	AgentSecretLiterals.Set("test-owner", "DB", []string{"pg-super-secret-99"})
	defer AgentSecretLiterals.Drop("test-owner")
	if got := RedactSecrets("connect pg-super-secret-99"); got != "connect [REDACTED:DB]" {
		t.Fatalf("got %q", got)
	}
}
