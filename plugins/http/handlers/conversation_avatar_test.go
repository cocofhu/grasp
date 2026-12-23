package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestConversationAvatarPatch(t *testing.T) {
	hn := newHarness(t)
	seedM4HTTPRows(t, hn,
		&conversationschema.Conversation{ID: "colors", UserID: "admin", Title: "First", Status: sessionstate.Running},
		&conversationschema.Conversation{ID: "other", UserID: "other-user", Title: "Private", Status: sessionstate.Running},
	)
	const path = "/api/conversations/colors"
	icon := avatar.Icon{Shape: "spark", Color: "pink"}
	patch := map[string]any{"avatar": icon}
	if w := hn.do(http.MethodPatch, "/api/conversations/other", patch); w.Code != http.StatusNotFound {
		t.Fatalf("foreign avatar patch status = %d", w.Code)
	}
	check := func(method string, body any, title string) {
		t.Helper()
		w := hn.do(method, path, body)
		var row struct {
			Title  string
			Avatar avatar.Icon
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &row) != nil || row.Title != title || row.Avatar != icon {
			t.Fatalf("%s status %d, saved presentation = %+v", method, w.Code, row)
		}
	}
	check(http.MethodPatch, patch, "First")
	check(http.MethodPatch, map[string]string{"title": "Renamed"}, "Renamed")
	for _, bad := range []avatar.Icon{{Shape: "unknown", Color: "pink"}, {Shape: "clover", Color: "unknown"}, {Shape: "circle"}, {Color: "red"}} {
		w := hn.do(http.MethodPatch, path, map[string]any{"title": "Invalid", "avatar": bad})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid avatar %+v returned %d", bad, w.Code)
		}
	}
	check(http.MethodGet, nil, "Renamed")
	icon = avatar.Icon{Shape: "heart", Color: "orange"}
	check(http.MethodPatch, map[string]any{"title": " Both ", "avatar": icon}, "Both")
	check(http.MethodGet, nil, "Both")
}
