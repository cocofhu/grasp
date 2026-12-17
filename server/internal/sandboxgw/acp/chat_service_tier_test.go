package acp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultChatModelEffortAndTierAreAppliedTogether(t *testing.T) {
	fast, clear := "fast", ""
	for _, tc := range []struct {
		name string
		tier *string
	}{
		{"enable", &fast}, {"clear", &clear}, {"preserve", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/login" {
					http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "test", Path: "/"})
					_, _ = w.Write([]byte(`{"ok":true}`))
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/model" || r.URL.Query().Get("chat") != "default" {
					t.Errorf("unexpected bridge request %s %s", r.Method, r.URL)
				}
				var settings map[string]string
				if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
					t.Error(err)
				}
				tier, sent := settings["serviceTier"]
				if settings["model"] != "gpt-6.2-sol" || settings["reasoningEffort"] != "ultra" ||
					sent != (tc.tier != nil) || (tc.tier != nil && tier != *tc.tier) {
					t.Errorf("unexpected settings: %v", settings)
				}
				_, _ = w.Write([]byte(`{"resumed":true}`))
			}))
			defer srv.Close()
			host, port := splitTestHost(t, srv.URL)
			resumed, err := SetChatModelSettings(context.Background(), host, port, "test", "gpt-6.2-sol", "ultra", tc.tier)
			if err != nil || !resumed {
				t.Fatalf("resumed=%v err=%v", resumed, err)
			}
		})
	}
}
