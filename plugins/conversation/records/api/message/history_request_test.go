package message

import "testing"

func TestHistoryLimit(t *testing.T) {
	var req ConversationHistoryRequest
	if err := req.ParseToolArguments(nil); err != nil || req.Limit != 20 {
		t.Fatalf("omitted limit = %d, %v", req.Limit, err)
	}
	for _, tc := range []struct {
		in   any
		want int
	}{
		{float64(3), 3}, {int(4), 4}, {1, 1}, {50, 50},
		{0, 0}, {51, 0}, {2.5, 0}, {"6", 0}, {"x", 0}, {true, 0}, {nil, 0}, {int64(5), 0},
	} {
		if err := req.ParseToolArguments(map[string]any{"limit": tc.in}); (err == nil) != (tc.want != 0) || err == nil && req.Limit != tc.want {
			t.Fatalf("limit(%v)=%d, %v want %d", tc.in, req.Limit, err, tc.want)
		}
	}
}
