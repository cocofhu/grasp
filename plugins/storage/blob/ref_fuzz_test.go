package blob

import "testing"

func FuzzParseRef(f *testing.F) {
	for _, input := range []string{"", "blob:artifact_01", " \tblob:ref-2\n", "text:ref-2"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip()
		}
		ref, err := ParseRef(input)
		if err != nil {
			return
		}
		formatted := ref.String()
		if got, err := ParseRef(formatted); err != nil || got != ref {
			t.Fatal("formatting changed the parsed blob reference")
		}
	})
}
