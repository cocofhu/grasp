package address

import "testing"

func TestEntry(t *testing.T) {
	for raw, want := range map[string]string{
		"":                                      "/",
		"/":                                     "/",
		"/a%2fb//c/?x=one+two&x=%2B&empty=":     "/a%2fb//c/?x=one+two&x=%2B&empty=",
		"/docs/a b?":                            "/docs/a%20b?",
		"/list?next=https://other.test/a?ref=b": "/list?next=https://other.test/a?ref=b",
	} {
		if got, err := Entry(raw); err != nil || got != want {
			t.Errorf("Entry(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"app", "//other.test/foo", "https://other.test", "/%zz", "/./x", "/%2E./x",
		"/app/../x", "/app#x", "/\\other", "/x?bad=one two", "/x\n"} {
		if entry, err := Entry(raw); err == nil || entry != "" {
			t.Errorf("invalid entry %q accepted as %q", raw, entry)
		}
	}
}
