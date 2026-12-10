package textutil

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRedactPresignedCredentials(t *testing.T) {
	raw := []byte(`{"download":"https://files.example.com/bucket/a?X-Amz-Credential=test-key%2Fregion\u0026X-Amz-Signature=example0123","plain":"https://example.com/a"}`)
	redacted := RedactPresignedCredentials(raw)
	if !json.Valid(redacted) || bytes.Contains(redacted, []byte("test-key")) || bytes.Contains(redacted, []byte("example0123")) {
		t.Fatal("S3 credentials remain in the event")
	}
	if !bytes.Contains(redacted, []byte("https://example.com/a")) {
		t.Fatal("unrelated links were not preserved")
	}
}
