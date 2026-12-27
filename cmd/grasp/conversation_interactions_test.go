package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
)

func TestCompiledConversationInteractions(t *testing.T) {
	const question, form = grants.ToolAskQuestion, grants.ToolAskForm
	options := func(values ...any) map[string]any {
		return map[string]any{"questions": []any{map[string]any{"prompt": "Choose", "options": values}}}
	}
	ask := options("A", map[string]any{"label": "B", "recommended": true})
	fields := map[string]any{"title": "Site", "fields": []any{map[string]any{"name": "url", "label": "URL", "type": "url", "required": true}}}

	for _, tc := range []struct {
		name      string
		args      map[string]any
		want      string
		questions []message.ReactQuestion
		forms     []message.ReactForm
	}{
		{question, ask, "ok: recorded 1 question ", []message.ReactQuestion{{ID: "q1", Prompt: "Choose", Options: []message.ReactOption{
			{ID: "o1", Label: "A"}, {ID: "o2", Label: "B", Recommended: true},
		}}}, nil},
		{form, fields, "ok: recorded the form (1 field) ", nil, []message.ReactForm{{Title: "Site", Fields: []message.ReactFormField{
			{Name: "url", Label: "URL", Type: message.FormFieldTypeURL, Required: true},
		}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core, chat, turn := openCompiledToolTurn(t, tc.name)
			call := toolapi.Invocation{SessionID: chat.ID, Token: mcptest.Grant(core.Mcp.Host, chat.ID), Arguments: tc.args}
			text, failed := mcptest.Call(t, core.Mcp.Host, tc.name, call)
			if failed || !strings.HasPrefix(text, tc.want) {
				t.Fatalf("unexpected result: %q, failed=%v", text, failed)
			}
			var rows []conversationschema.ConversationMessage
			if err := core.Storage.DB.Find(&rows).Error; err != nil || len(rows) != 1 {
				t.Fatalf("expected one reply, got %d: %v", len(rows), err)
			}
			row := rows[0]
			if row.SessionID != chat.ID || row.ID != "reply:"+turn.ID || row.Status != message.ConversationMessageStatusUnset ||
				!reflect.DeepEqual(row.Questions, tc.questions) || !reflect.DeepEqual(row.Forms, tc.forms) {
				t.Fatalf("wrong pending reply: %+v", row)
			}
		})
	}

	t.Run("rejected", func(t *testing.T) {
		core, chat, _ := openCompiledToolTurn(t, question)
		db := core.Storage.DB
		reject := func(token, name string, args map[string]any) {
			t.Helper()
			text, failed := mcptest.Call(t, core.Mcp.Host, name, toolapi.Invocation{SessionID: chat.ID, Token: token, Arguments: args})
			var count int64
			if err := db.Model(&conversationschema.ConversationMessage{}).Count(&count).Error; err != nil || count != 0 || !failed {
				t.Fatalf("%s: %q, failed=%v, replies=%d, err=%v", name, text, failed, count, err)
			}
		}
		reject("wrong", question, ask)
		reject(mcptest.Grant(core.Mcp.Host, chat.ID), form, fields)
		reject(mcptest.Grant(core.Mcp.Host, chat.ID), question, options("A", map[string]any{"label": " "}))
		reject(mcptest.Grant(core.Mcp.Host, chat.ID), question, options(map[string]any{"id": "x", "label": "A"}, map[string]any{"id": "x", "label": "B"}))
		if err := db.Model(&chat).Update("status", sessionstate.Closed).Error; err != nil {
			t.Fatal(err)
		}
		reject(mcptest.Grant(core.Mcp.Host, chat.ID), question, ask)
	})
}
