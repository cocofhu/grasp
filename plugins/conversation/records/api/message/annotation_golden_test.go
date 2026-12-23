package message

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

func annotationFixtures() [][]ReactAnnotation {
	return [][]ReactAnnotation{
		nil,
		{{JSONPath: "findings[r1].title", Label: "发现 A", Note: "更具体"}},
		{{Selector: "#hero h1", URL: "http://x/", TagName: "h1", Text: "Hello  world", OuterHTML: "<h1>Hello</h1>"}},
		{{JSONPath: "summary", Quote: "划选的一段原文", Label: "概述", Note: "改这句", Truncated: true}},
		{{Selector: "#cta", Quote: "Buy now", URL: "http://x/p", TagName: "button", Note: "改颜色", Truncated: true}},
		{{Quote: "未绑定摘录", Truncated: true, Note: ""}, {Quote: "另一个", Label: "L"}},
		{{Label: "孤立", Note: "说明"}, {Selector: ".a", TagName: "div"}, {Selector: ".b", Text: "只有文本"}},
	}
}

func annotationRecord(l lang.Tag) map[string]string {
	out := map[string]string{}
	for i, anns := range annotationFixtures() {
		for _, text := range []string{"", "  请改一下  "} {
			out[string(rune('a'+i))+"|"+text] = RenderAnnotatedPrompt(l, text, anns)
		}
	}
	for _, c := range []struct {
		text   string
		files  []string
		images int
	}{{"", nil, 0}, {"hi", nil, 2}, {"", []string{"a.txt", " ", "b.pdf"}, 1}, {"x", []string{"a.txt"}, 0}} {
		b, _ := json.Marshal(c.files)
		out["steer|"+c.text+string(b)+string(rune('0'+c.images))] = SteerText(l, c.text, c.files, c.images)
	}
	return out
}

// testdata/annotations_zh.json was recorded from the code before annotations
// and attachments moved to the prompts catalog.
func TestAnnotationsMatchRecordedChinese(t *testing.T) {
	raw, err := os.ReadFile("testdata/annotations_zh.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	got := annotationRecord(lang.ZH)
	if len(got) != len(want) {
		t.Fatalf("%d cases, recorded %d", len(got), len(want))
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%q:\n got %q\nwant %q", k, got[k], w)
		}
	}
	for k, en := range annotationRecord(lang.EN) {
		for _, r := range en {
			if unicode.Is(unicode.Han, r) && !strings.ContainsRune(fixtureText, r) {
				t.Errorf("%q: Chinese platform text in English: %q", k, en)
				break
			}
		}
	}
}

// fixtureText is every user-supplied string in the fixtures.
var fixtureText = func() string {
	var b strings.Builder
	for _, anns := range annotationFixtures() {
		for _, a := range anns {
			b.WriteString(a.Label + a.Note + a.Quote + a.Text)
		}
	}
	return b.String() + "请改一下"
}()
