package textutil

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	cases := map[string]string{
		"plain text":                              "plain text",
		"key sk-abcdefghijklmnopqrstu end":        "key **** end",
		"ghp_abcdefghijklmnopqrstuvwxyz":          "****",
		"Authorization: Bearer abcdefghijklmnopq": "Authorization: ****",
		"password=hunter22 ok":                    "password=**** ok",
		"token: short":                            "token: short",
	}
	for in, want := range cases {
		if got := RedactSecrets(in); got != want {
			t.Errorf("RedactSecrets(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactSecretsCredentialFormats(t *testing.T) {
	awsID := "AKIA" + strings.Repeat("A", 16)
	googleKey := "AIza" + strings.Repeat("B", 34) + "-"
	gitlabToken := "glpat-" + strings.Repeat("c", 19) + "-"
	stripeKey := "sk_live_" + strings.Repeat("d", 24)
	jwt := "eyJhbGciOiJIUzI1NiJ9.dGVzdA.dGVzdC1zaWduYXR1cmU"
	const pemType = "PRIVATE" + " KEY"
	pem := "-----BEGIN " + pemType + "-----\nnot-a-real-key\n-----END " + pemType + "-----"
	cases := map[string]string{
		"AWS identifier " + awsID:                              "AWS identifier ****",
		`{"key":"` + googleKey + `"}`:                          `{"key":"****"}`,
		"client --api-key " + gitlabToken:                      "client --api-key ****",
		"payment key " + stripeKey:                             "payment key ****",
		"session " + jwt:                                       "session ****",
		"key file:\n" + pem + "\nend":                          "key file:\n****\nend",
		"open postgres://user:sample%40password@db:5432/app":   "open postgres://user:****@db:5432/app",
		"open redis://:sample@cache:6379/0":                    "open redis://:****@cache:6379/0",
		"open postgres://user@db:5432/app and https://db:443/": "open postgres://user@db:5432/app and https://db:443/",
	}
	for input, want := range cases {
		got := RedactSecrets(input)
		if got != want || RedactSecrets(got) != want {
			t.Errorf("redaction of synthetic input %q = %q, want %q", input, got, want)
		}
	}
}
