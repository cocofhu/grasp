package message

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func TestReactOptionDemoHtmlJSON(t *testing.T) {
	opt := ReactOption{ID: "a", Label: "A", DemoHtml: "<!doctype html><html></html>"}
	b, err := json.Marshal(opt)
	if err != nil {
		t.Fatal(err)
	}
	var back ReactOption
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.DemoHtml != opt.DemoHtml {
		t.Fatalf("DemoHtml roundtrip = %q want %q", back.DemoHtml, opt.DemoHtml)
	}
}

func TestRenderAnnotations(t *testing.T) {
	if RenderAnnotations(lang.ZH, nil) != "" {
		t.Fatal("nil annotations should render empty")
	}
	got := RenderAnnotations(lang.ZH, []ReactAnnotation{
		{JSONPath: "findings[r1].title", Label: "发现 A", Note: "更具体"},
		{Selector: "#hero h1", URL: "http://127.0.0.1:5173/settings?tab=1", Note: ""},
		{JSONPath: "summary", Quote: "划选的一段原文", Label: "概述", Note: "改这句"},
		{Quote: "未绑定摘录", Truncated: true, Note: ""},
	})
	for _, part := range []string{
		"字段路径", "findings[r1].title", "(发现 A)", "更具体",
		"页面元素", "#hero h1", "(见下方文字说明)",
		"页面 URL: http://127.0.0.1:5173/settings?tab=1",
		"引用原文", "划选的一段原文", "未绑定摘录", "已截断", "段落摘录",
	} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in:\n%s", part, got)
		}
	}
}

func TestRenderAnnotationsPickContext(t *testing.T) {
	got := RenderAnnotations(lang.ZH, []ReactAnnotation{
		{
			Selector:  "main > section:nth-of-type(2) > h2",
			URL:       "http://10.0.0.5:5173/pricing",
			TagName:   "h2",
			Text:      "  Choose\n your   plan ",
			OuterHTML: "<h2 class=\"title\">\n  Choose your plan\n</h2>",
		},
		{Selector: "#only-tag", TagName: "button"},
	})
	for _, part := range []string{
		"页面 URL: http://10.0.0.5:5173/pricing",
		"标签: h2 · 可见文本: 「Choose your plan」",
		"HTML: <h2 class=\"title\"> Choose your plan </h2>",
		"`#only-tag`",
		"标签: button\n",
	} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in:\n%s", part, got)
		}
	}
	if strings.Contains(got, "可见文本: 「」") || strings.Count(got, "HTML:") != 1 {
		t.Fatalf("empty pick fields should be omitted:\n%s", got)
	}
}

func TestRenderAnnotationsClipsPickContext(t *testing.T) {
	longText := strings.Repeat("字", annotationTextMaxRunes+50)
	longHTML := "<div>" + strings.Repeat("x", annotationHTMLMaxRunes*2) + "</div>"
	got := RenderAnnotations(lang.ZH, []ReactAnnotation{{Selector: "#big", Text: longText, OuterHTML: longHTML}})
	if !strings.Contains(got, "「"+strings.Repeat("字", annotationTextMaxRunes)+"…」") {
		t.Fatalf("text not clipped to %d runes:\n%s", annotationTextMaxRunes, got)
	}
	if strings.Contains(got, strings.Repeat("字", annotationTextMaxRunes+1)) {
		t.Fatal("text longer than the clamp leaked into the prompt")
	}
	htmlLine := got[strings.Index(got, "HTML: ")+len("HTML: "):]
	htmlLine = strings.TrimSuffix(htmlLine, "\n")
	if n := len([]rune(htmlLine)); n != annotationHTMLMaxRunes+1 {
		t.Fatalf("html runes=%d want %d", n, annotationHTMLMaxRunes+1)
	}
}

func TestNormalizePreviewPicksCountsOnlyUsableSelectors(t *testing.T) {
	picks := []ReactAnnotation{
		{Selector: "  "},
		{Selector: "  #save ", Text: "Save\n   changes", Note: "untrusted", Quote: "untrusted", TagName: strings.Repeat("ç", 33)},
		{Selector: "#cancel"},
	}
	want := ReactAnnotation{Selector: "#save", Text: "Save changes", TagName: strings.Repeat("ç", 32) + "…"}
	if got := NormalizePreviewPicks(picks, 1); len(got) != 1 || got[0] != want {
		t.Fatalf("normalized picks = %+v, want only %+v", got, want)
	}
}
