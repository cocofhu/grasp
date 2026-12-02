package textutil

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSecretLiterals(t *testing.T) {
	s := &SecretLiterals{}
	if got := s.Redact("nothing registered"); got != "nothing registered" {
		t.Fatal(got)
	}
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ\nAAAAMwAAAAtzc2gtZWQyNTUxOQAAACD\n-----END OPENSSH PRIVATE KEY-----"
	s.Set("cred-a", `Prod "box"]`, []string{"short", "hunter2-password", key})
	s.Set("cred-b", "API", []string{"hunter2-password-longer"})

	if got := s.Redact("pw=hunter2-password-longer and hunter2-password, short"); got != "pw=[REDACTED:API] and [REDACTED:Prod box], short" {
		t.Fatalf("got %q", got)
	}
	frame, _ := json.Marshal(map[string]string{"text": "cat key\n" + key})
	out := string(s.RedactBytes(frame))
	if strings.Contains(out, "b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ") || !json.Valid([]byte(out)) || !strings.Contains(out, "[REDACTED:Prod box]") {
		t.Fatalf("frame = %s", out)
	}
	if got := s.Redact("partial AAAAMwAAAAtzc2gtZWQyNTUxOQAAACD line"); strings.Contains(got, "AAAAMw") {
		t.Fatalf("key line kept: %q", got)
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
