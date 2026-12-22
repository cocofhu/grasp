package textutil

import "testing"

func FuzzRedactSecrets(f *testing.F) {
	for _, input := range []string{"", "plain text", "token: sample-value", "password=test-example\nnext line", "Authorization: Bearer abcdefghijklmnopq"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip()
		}
		redacted := RedactSecrets(input)
		if RedactSecrets(redacted) != redacted {
			t.Fatal("redacting the output a second time changed it")
		}
	})
}
