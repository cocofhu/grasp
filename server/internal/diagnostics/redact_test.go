package diagnostics

import (
	"strings"
	"testing"
)

func TestDiagnosticRedactionCoversBoundValuesAndCredentialShapes(t *testing.T) {
	mask := NewRedactor([]string{"opaque-later", "opaque-earlier", "opaque-earlier"})
	input := `{"error":"opaque-earlier and opaque-later","credentials":{"x":"other"},"imageData":"private-image","result":"https://u:pass@example.com/api?sig=one-time","headers":"Cookie: name=cookie-value\nAuthorization: Bearer bearer-value","private":"-----BEGIN PRIVATE KEY-----\nmy-key-material\n-----END PRIVATE KEY-----","content":[{"type":"image","data":"private-entire-image"}],"message":"allowed data:image/png;base64,binaryData=="}`
	got := string(mask.JSON([]byte(input)))
	for _, value := range []string{"opaque-earlier", "opaque-later", "other", "private-image", "u:pass", "one-time", "cookie-value", "bearer-value", "my-key-material", "private-entire-image", "binaryData"} {
		if strings.Contains(got, value) {
			t.Errorf("retained %q in %s", value, got)
		}
	}
	if !strings.Contains(got, "allowed") || !strings.Contains(got, "example.com") {
		t.Fatalf("lost non-secret context: %s", got)
	}
}

func TestRedactionPreservesUsageAndShortLiterals(t *testing.T) {
	mask := NewRedactor([]string{"1", "true", "opaque-credential"})
	raw := `{"input_tokens":123,"max_tokens":4096,"cacheReadTokens":3,"outputTokens":11,"access_tokens":["short"],"X-Api-Key":"header-value","token":"1","detail":"1 true max_tokens: 4096 secret=x opaque-credential"}`
	got := string(mask.JSON([]byte(raw)))
	for _, want := range []string{`"input_tokens":123`, `"max_tokens":4096`, `"cacheReadTokens":3`, `"outputTokens":11`, "1 true max_tokens: 4096"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %s in %s", want, got)
		}
	}
	for _, leak := range []string{`"token":"1"`, "short", "header-value", "secret=x", "opaque-credential"} {
		if strings.Contains(got, leak) {
			t.Errorf("retained %s in %s", leak, got)
		}
	}
}
