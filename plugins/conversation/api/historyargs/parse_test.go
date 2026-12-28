package historyargs

import (
	"encoding/json"
	"testing"
)

func TestHistoryPageArguments(t *testing.T) {
	req, err := Parse(map[string]any{"view": "messages", "cursor": "opaque"})
	if err != nil || req.View != "messages" || req.Cursor != "opaque" || req.Limit != 20 {
		t.Fatalf("page = %+v, %v", req, err)
	}
	for _, args := range []map[string]any{
		{"view": ""}, {"view": nil}, {"view": "all"}, {"cursor": nil}, {"cursor": 1},
		{"ref": "attached"}, {"sessionId": "other"}, {"conversationId": "other"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("accepted invalid page arguments %v", args)
		}
	}
}

func TestHistoryLimit(t *testing.T) {
	if req, err := Parse(nil); err != nil || req.Limit != 20 {
		t.Fatalf("omitted limit = %d, %v", req.Limit, err)
	}
	for _, tc := range []struct {
		in   any
		want int
	}{
		{float64(3), 3}, {int(4), 4}, {1, 1}, {50, 50},
		{json.Number("2.0"), 2}, {json.Number("5e1"), 50}, {json.Number("2.0000000000000000001"), 0},
		{0, 0}, {51, 0}, {2.5, 0}, {"6", 0}, {"x", 0}, {true, 0}, {nil, 0}, {int64(5), 0},
	} {
		if req, err := Parse(map[string]any{"limit": tc.in}); (err == nil) != (tc.want != 0) || err == nil && req.Limit != tc.want {
			t.Fatalf("limit(%v)=%d, %v want %d", tc.in, req.Limit, err, tc.want)
		}
	}
}
