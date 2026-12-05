package i18n

import (
	"regexp"
	"slices"
	"testing"
	"unicode"
)

var verb = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z%]`)

func TestCatalogsMatch(t *testing.T) {
	for key, zhText := range zh {
		enText, ok := en[key]
		if !ok {
			t.Errorf("%s: no English entry", key)
			continue
		}
		if a, b := verb.FindAllString(zhText, -1), verb.FindAllString(enText, -1); !slices.Equal(a, b) {
			t.Errorf("%s: verbs differ: zh %v, en %v", key, a, b)
		}
		for _, r := range enText {
			if unicode.Is(unicode.Han, r) {
				t.Errorf("%s: English entry has Chinese: %q", key, enText)
				break
			}
		}
	}
	for key := range en {
		if _, ok := zh[key]; !ok {
			t.Errorf("%s: no Chinese entry", key)
		}
	}
}

func TestLanguageFollowsTheAgent(t *testing.T) {
	t.Setenv(EnvLanguage, "")
	if Language() != "zh-CN" || T(QueueFull, 3) != "消息队列已满（最多 3 条），请等待当前回复结束后再发" {
		t.Fatalf("unset language: %q %q", Language(), T(QueueFull, 3))
	}
	t.Setenv(EnvLanguage, "en")
	if got := T(QueueFull, 3); got != "The message queue is full (at most 3 messages); wait for the current reply to finish before sending" {
		t.Fatalf("en: %q", got)
	}
	if F("missing_key") != "missing_key" {
		t.Fatal("an unknown key renders as itself")
	}
}
