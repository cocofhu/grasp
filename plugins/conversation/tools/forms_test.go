package tools

import (
	"testing"
)

func TestParseForms(t *testing.T) {
	forms := parseForms(map[string]any{
		"title": "Env",
		"fields": []any{
			map[string]any{"name": "db_url", "label": "数据库", "type": "url", "why": "plan gap"},
			map[string]any{"name": "password", "label": "密码", "type": "text"},
			map[string]any{"name": "bad", "label": "x", "type": "password"}, // rejected
			map[string]any{"name": "nolabel"},                               // rejected
		},
	})
	if len(forms) != 1 || len(forms[0].Fields) != 2 {
		t.Fatalf("got %+v", forms)
	}
	if forms[0].Fields[0].Why != "plan gap" || forms[0].Fields[1].Type != "text" {
		t.Fatalf("fields: %+v", forms[0].Fields)
	}
	if parseForms(map[string]any{"fields": []any{}}) != nil {
		t.Fatal("empty fields")
	}
	if parseForms(nil) != nil {
		t.Fatal("nil args")
	}

	multi := parseForms(map[string]any{
		"forms": []any{
			map[string]any{
				"title": "A",
				"fields": []any{
					map[string]any{"name": "host", "label": "主机", "type": "", "placeholder": "h", "value": "localhost", "required": true, "reason": "from plan"},
					"skip-me",
				},
			},
			map[string]any{"title": "empty"},
			"not-object",
		},
	})
	if len(multi) != 1 || len(multi[0].Fields) != 1 {
		t.Fatalf("forms[]: %+v", multi)
	}
	f := multi[0].Fields[0]
	if f.Type != "text" || f.Placeholder != "h" || f.Value != "localhost" || !f.Required || f.Why != "from plan" {
		t.Fatalf("field extras: %+v", f)
	}
	if asBool("true") != true || asBool("1") != true || asBool("no") || asBool(1) {
		t.Fatal("asBool branches")
	}
}
