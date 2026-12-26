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
		"/%2Fother", "/%5cother", "/app/../x", "/app#x", "/\\other", "/x?bad=one two", "/x\n"} {
		if entry, err := Entry(raw); err == nil || entry != "" {
			t.Errorf("invalid entry %q accepted as %q", raw, entry)
		}
		if got, ok := Unmount(Mount("chat", 5173)+raw, "chat", 5173); ok || got != (Target{}) {
			t.Errorf("invalid mounted entry %q accepted as %+v", raw, got)
		}
	}
}

func TestUnmount(t *testing.T) {
	const mount = "/preview/chat/5173"
	for _, raw := range []string{mount, mount + "?x=1", mount + "0/app", "/preview/other/5173/app"} {
		if got, ok := Unmount(raw, "chat", 5173); ok || got != (Target{}) {
			t.Errorf("Unmount(%q) = %+v, %v, want no target", raw, got, ok)
		}
	}
	for _, entry := range []string{"/", "/nested/a%2fb//item?x=a%2Bb&x=b+c&empty=&next=%2Fcart", "/list?"} {
		if got, ok := Unmount(mount+entry, "chat", 5173); !ok || got != (Target{Mount: mount, Entry: entry}) {
			t.Errorf("Unmount(%q) = %+v, %v", mount+entry, got, ok)
		}
	}
}
