package solodiag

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
