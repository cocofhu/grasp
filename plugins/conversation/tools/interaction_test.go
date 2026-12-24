package tools

import "testing"

func TestQuestionArguments(t *testing.T) {
	// parseQuestions accepts bare-string and object options, fills ids, and
	// skips prompt-less entries.
	qs := parseQuestions([]any{
		map[string]any{"text": "问题一", "options": []any{"A", map[string]any{"id": "b", "label": "B"}}},
		map[string]any{"id": "x", "prompt": "问题二", "allowMultiple": true},
		map[string]any{"foo": "bar"}, // no prompt -> skipped
		"not-an-object",              // skipped
	})
	if len(qs) != 2 || qs[0].ID != "q1" || qs[1].ID != "x" || !qs[1].AllowMultiple {
		t.Fatalf("parseQuestions = %+v", qs)
	}
	if parseQuestions("not-a-list") != nil {
		t.Error("parseQuestions non-list -> nil")
	}

	// Single-select: at most one recommended kept (first wins).
	rq := parseQuestions([]any{
		map[string]any{"prompt": "选一个", "options": []any{
			map[string]any{"label": "A"},
			map[string]any{"label": "B", "recommended": true},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(rq) != 1 || len(rq[0].Options) != 3 {
		t.Fatalf("recommended parse shape = %+v", rq)
	}
	if rq[0].Options[0].Recommended || !rq[0].Options[1].Recommended || rq[0].Options[2].Recommended {
		t.Fatalf("expected only the first recommended kept for single-select, got %+v", rq[0].Options)
	}

	// Multi-select: keep every recommended mark.
	mq := parseQuestions([]any{
		map[string]any{"prompt": "多选", "allowMultiple": true, "options": []any{
			map[string]any{"label": "A", "recommended": true},
			map[string]any{"label": "B"},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(mq) != 1 || len(mq[0].Options) != 3 || !mq[0].AllowMultiple {
		t.Fatalf("multi recommended parse shape = %+v", mq)
	}
	if !mq[0].Options[0].Recommended || mq[0].Options[1].Recommended || !mq[0].Options[2].Recommended {
		t.Fatalf("expected all recommended kept for multi-select, got %+v", mq[0].Options)
	}

	// demoHtml is parsed and preserved; empty values are ignored.
	dh := parseQuestions([]any{
		map[string]any{"prompt": "UI?", "options": []any{
			map[string]any{"label": "A", "demoHtml": "<!doctype html><html></html>", "recommended": true},
			map[string]any{"label": "B", "demoHtml": ""},
			"纯文字",
		}},
	})
	if len(dh) != 1 || len(dh[0].Options) != 3 {
		t.Fatalf("demoHtml parse shape = %+v", dh)
	}
	if dh[0].Options[0].DemoHtml != "<!doctype html><html></html>" || !dh[0].Options[0].Recommended {
		t.Fatalf("demoHtml + recommended = %+v", dh[0].Options[0])
	}
	if dh[0].Options[1].DemoHtml != "" || dh[0].Options[2].DemoHtml != "" {
		t.Fatalf("empty demoHtml should be ignored, got %+v", dh[0].Options[1:])
	}

}

func TestAsBoolHelpers(t *testing.T) {
	if !asBool(true) || !asBool("true") || !asBool("1") {
		t.Fatal("asBool true cases")
	}
	if asBool(false) || asBool("no") || asBool(0) || asBool(nil) || asBool(float64(1)) {
		t.Fatal("asBool false cases")
	}
	if firstNonEmpty("", "b") != "b" || firstNonEmpty("a", "b") != "a" {
		t.Fatal("firstNonEmpty")
	}
}

func TestAsBool(t *testing.T) {
	if !asBool(true) || !asBool("true") || !asBool("1") || asBool("no") || asBool(3) {
		t.Error("asBool wrong")
	}
}
