package lang

import "testing"

func TestParse(t *testing.T) {
	for _, value := range []Tag{"", ZH, EN} {
		if got, err := Parse(string(value)); err != nil || got != value {
			t.Errorf("Parse(%q) = %q, %v", value, got, err)
		}
	}
	for _, value := range []string{"fr", "EN", "en-US", " en", "zh-cn", " "} {
		if got, err := Parse(value); err == nil || got != "" {
			t.Errorf("Parse(%q) = %q, %v, want a validation error", value, got, err)
		}
	}
}

func TestOrDefault(t *testing.T) {
	for value, want := range map[Tag]Tag{"": ZH, ZH: ZH, EN: EN, "fr": ZH, "EN": ZH} {
		if got := OrDefault(value); got != want {
			t.Errorf("OrDefault(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	configured := []string{"", string(ZH), string(EN), "fr"}
	want := [][]Tag{{ZH, ZH, EN, ZH}, {ZH, ZH, ZH, ZH}, {EN, EN, EN, EN}, {ZH, ZH, EN, ZH}}
	for i, workflow := range configured {
		for j, agent := range configured {
			if got := Resolve(workflow, agent); got != want[i][j] {
				t.Errorf("Resolve(%q, %q) = %q, want %q", workflow, agent, got, want[i][j])
			}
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
