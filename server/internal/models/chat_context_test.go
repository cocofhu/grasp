package models

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestActiveChatContextWithStoredCommands(t *testing.T) {
	archived := ReactMessage{Role: ReactMessageRoleHuman, Text: "archived"}
	newChat := ReactMessage{Role: ReactMessageRoleHuman, ContextCommand: "new"}
	compact := ReactMessage{Role: ReactMessageRoleHuman, ContextCommand: "compact"}
	handoff := ReactMessage{Role: ReactMessageRoleAgent, Handoff: true}
	failed := ReactMessage{Role: ReactMessageRoleAgent, Outcome: OutcomeFailed}
	completed := ReactMessage{Role: ReactMessageRoleAgent, Text: "completed"}

	cases := []struct {
		name    string
		history []ReactMessage
		want    ChatContext
	}{
		{
			name:    "plain transcript",
			history: []ReactMessage{archived, completed},
			want:    ChatContext{Messages: []ReactMessage{archived, completed}},
		},
		{
			name:    "reset excludes archived messages and remains pending through handoff",
			history: []ReactMessage{archived, newChat, handoff},
			want:    ChatContext{Messages: []ReactMessage{handoff}, Started: true, Pending: "new"},
		},
		{
			name:    "compaction keeps earlier messages and remains pending after a failure",
			history: []ReactMessage{archived, compact, failed},
			want:    ChatContext{Messages: []ReactMessage{archived, failed}, Pending: "compact"},
		},
		{
			name:    "successful reply completes latest command",
			history: []ReactMessage{archived, newChat, compact, completed},
			want:    ChatContext{Messages: []ReactMessage{completed}, Started: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ActiveChatContext(tc.history); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ActiveChatContext = %#v, want %#v", got, tc.want)
			}
		})
	}

	for _, row := range []ReactMessage{newChat, compact} {
		got, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"role":"human","text":"","at":"","contextCommand":"` + row.ContextCommand + `"}`
		if string(got) != want {
			t.Errorf("stored command JSON = %s, want %s", got, want)
		}
	}
}
