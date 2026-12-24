package mcp

import "testing"

func TestHistoryLimit(t *testing.T) {
	if limit, ok := historyLimit(nil); !ok || limit != 20 {
		t.Fatalf("omitted limit = %d, %t", limit, ok)
	}
	for _, tc := range []struct {
		in   any
		want int
	}{
		{float64(3), 3}, {int(4), 4}, {1, 1}, {50, 50},
		{0, 0}, {51, 0}, {2.5, 0}, {"6", 0}, {"x", 0}, {true, 0}, {nil, 0}, {int64(5), 0},
	} {
		if got, ok := historyLimit(map[string]any{"limit": tc.in}); ok != (tc.want != 0) || ok && got != tc.want {
			t.Fatalf("limit(%v)=%d, %t want %d", tc.in, got, ok, tc.want)
		}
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
