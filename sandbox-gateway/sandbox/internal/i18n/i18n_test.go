package i18n

import (
	"strings"
	"testing"
	"unicode"
)

func TestCatalog(t *testing.T) {
	for key, text := range en {
		if text == "" || strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("%s: invalid English entry: %q", key, text)
		}
	}
}

func TestRender(t *testing.T) {
	if got := T(QueueFull, 3); got != "The message queue is full (at most 3 messages); wait for the current reply to finish before sending" {
		t.Fatalf("en: %q", got)
	}
	if F("missing_key") != "missing_key" {
		t.Fatal("an unknown key renders as itself")
	}
}
