package kimicode

import (
	"strings"
	"testing"

	"backend/internal/i18n"
)

func TestExplainClassifiesFailuresWithoutTheKey(t *testing.T) {
	secret := "sk-live-secret-value"
	cases := []struct {
		in, want string
	}{
		{"KIMI_CODE_API_KEY is unset", i18n.T(i18n.KimiMissingKey)},
		{"api_key_env KIMI_CODE_API_KEY missing", i18n.T(i18n.KimiMissingKey)},
		{"401 Unauthorized: invalid api key " + secret, i18n.T(i18n.KimiSiteMismatch)},
		{`{"error":{"type":"invalid_api_key"}}`, i18n.T(i18n.KimiSiteMismatch)},
		{"404 resource_not_found_error model " + secret, i18n.T(i18n.KimiModelUnavailable)},
		{"model does not exist", i18n.T(i18n.KimiModelUnavailable)},
		{"模型不存在", i18n.T(i18n.KimiModelUnavailable)},
	}
	for _, tc := range cases {
		got := Explain(tc.in, secret)
		if got != tc.want || strings.Contains(got, secret) {
			t.Fatalf("Explain(%q)=%q", tc.in, got)
		}
	}
	other := Explain("workspace is busy "+secret, secret)
	if strings.Contains(other, secret) || !strings.Contains(other, "••••") {
		t.Fatal(other)
	}
}
