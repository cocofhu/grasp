package i18n

import "testing"

func TestOrDefault(t *testing.T) {
	for value, want := range map[Tag]Tag{"": ZH, ZH: ZH, EN: EN, "fr": ZH, "EN": ZH} {
		if got := OrDefault(value); got != want {
			t.Errorf("OrDefault(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestFromAcceptLanguage(t *testing.T) {
	for header, want := range map[string]Tag{
		"":                           ZH,
		"en-US,en;q=0.9,zh-CN;q=0.8": EN,
		"zh-CN,zh;q=0.9,en;q=0.8":    ZH,
		"fr-FR, en;q=0.5":            EN,
		"de":                         ZH,
		" EN-gb ":                    EN,
	} {
		if got := FromAcceptLanguage(header); got != want {
			t.Errorf("%q = %q, want %q", header, got, want)
		}
	}
}
