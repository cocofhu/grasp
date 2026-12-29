package turn

import (
	"strings"
	"testing"
)

func TestNativeTitle(t *testing.T) {
	c := TitleContext{
		Current: "Demo internal project。",
		Text:    "Databases for the project require an upgrade.",
		Prompt:  "Reference block\ninternal notes\n\nDatabases for the project require an upgrade.",
	}
	for _, tc := range []struct {
		name    string
		updates []string
		want    string
	}{
		{"previous turn", []string{"Demo internal project。"}, ""},
		{"normalized", []string{" demo\t INTERNAL  project "}, ""},
		{"longer echo", []string{"Demo internal project。Next item"}, ""},
		{"truncated", []string{"Demo internal…", "Demo inter", "Databases..."}, ""},
		{"current turn", []string{"Databases  for the project require an upgrade"}, ""},
		{"reference", []string{"Reference", "Reference block internal"}, ""},
		{"first usable", []string{"New chat", "token=example", "Demo internal project。", "DB Upgrade", "Later name", "Grasp"}, "DB Upgrade"},
		{"topic", []string{"Databases"}, "Databases"},
		{"placeholder after name", []string{"Review of titles", "New Chat"}, "Review of titles"},
		{"two names", []string{"Review of titles", "Later name"}, "Review of titles"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.NativeTitle(tc.updates); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	text := strings.Repeat("🚀", 70)
	c = TitleContext{Current: FirstTitle(text), Text: text, Prompt: text}
	if got := c.NativeTitle([]string{text, "Launch plan"}); got != "Launch plan" {
		t.Fatalf("long echo: %q", got)
	}
}
