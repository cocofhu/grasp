package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func conversationHistoryFixture(t *testing.T) (*ConversationHistoryService, *gorm.DB, sandboxapi.SessionBinding) {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	sb := sandboxschema.Sandbox{ID: 901, Name: "history-sandbox", Status: "running"}
	session := conversationschema.Conversation{ID: "current-generation", ChatID: "current-chat", UserID: "alice", AgentName: "dev", SandboxID: sb.ID, Status: sessionstate.Running, Title: "订单页面"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	binding := sandboxapi.SessionBinding{SandboxID: sb.ID, SessionID: session.ID, UserID: session.UserID, AgentName: session.AgentName, ChatID: session.ChatID}
	svc := New(storage.NewRecords(db), func(_ context.Context, sessionID string) (sandboxapi.SessionBinding, bool) {
		return binding, sessionID == session.ID
	})
	plugintest.UseReferences(t, db, svc)
	return svc, db, binding
}

func TestConversationHistoryPagesOriginalMessagesWithinSnapshot(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	for i := 1; i <= 6; i++ {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("m%d", i), SessionID: sb.SessionID, Role: "user", Content: fmt.Sprintf("要求%d", i), CreatedAt: at.Add(time.Duration(i) * time.Second)}
		if i == 6 {
			row.Content = strings.Repeat("完整原文", 1000)
			row.Images = []blob.PromptImage{{Data: "inline bytes must not leak", Ref: "blob:attachment", Name: "screen.png", MimeType: "image/png"}}
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "messages", Limit: 2})
	// m6 alone fills the page budget; it is never cut.
	if err != nil || len(first.Messages) != 1 || first.Messages[0].ID != "m6" || !first.HasMore {
		t.Fatalf("first page: %+v %v", first, err)
	}
	if len([]rune(first.Messages[0].Content)) != 4000 || first.Messages[0].Images[0].Data != "" || first.Messages[0].Images[0].Ref != "blob:attachment" {
		t.Fatal("message truncated or inline image exposed")
	}
	if err := db.Create(&conversationschema.ConversationMessage{ID: "m7", SessionID: sb.SessionID, Role: "assistant", Content: "new after snapshot", CreatedAt: at.Add(time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	second, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "messages", Limit: 2, Cursor: first.NextCursor})
	if err != nil || second.HistoryVersion != first.HistoryVersion || len(second.Messages) != 2 || second.Messages[0].ID != "m4" || second.Messages[1].ID != "m5" {
		t.Fatalf("second page drifted: %+v %v", second, err)
	}
	last, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "summary", Limit: 3, Cursor: second.NextCursor})
	if err != nil || last.HasMore || last.NextCursor != "" || last.Messages[0].ID != "m1" || !strings.Contains(last.Summary, "范围 m1 至 m5") {
		t.Fatalf("last page: %+v %v", last, err)
	}
}

func TestConversationHistoryPagesFitTheBudget(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	output := strings.Repeat("测试输出", 1000)
	for i := 1; i <= 30; i++ {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("m%02d", i), SessionID: sb.SessionID, Role: "assistant", Content: fmt.Sprintf("第%d轮完成", i), CreatedAt: at.Add(time.Duration(i) * time.Second)}
		for j := 0; j < 3; j++ {
			call := fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"bash"}}}`, j)
			status := "completed"
			if j == 0 {
				status = "failed"
			}
			done := fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"t%d","status":%q,"content":[{"type":"content","content":{"type":"text","text":%q}}]}}}`, j, status, output)
			row.Events = append(row.Events, json.RawMessage(call), json.RawMessage(done))
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	req := messageapi.ConversationHistoryRequest{View: "summary", Limit: 50}
	pages := 0
	for ; ; pages++ {
		page, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, req)
		if err != nil {
			t.Fatal(err)
		}
		if encoded, _ := json.Marshal(page); len(encoded) > historyPageBytes+1024 {
			t.Fatalf("page %d is %d bytes", pages, len(encoded))
		}
		for _, m := range page.Messages {
			if seen[m.ID] || len(m.ToolResults) != 3 || len([]rune(m.ToolResults[0].Text)) != historyToolTextRunes+1 || m.ToolResults[1].Text != "" {
				t.Fatalf("message %s repeated or its tools unbounded", m.ID)
			}
			seen[m.ID] = true
		}
		if !page.HasMore {
			break
		}
		req = messageapi.ConversationHistoryRequest{View: "messages", Limit: 50, Cursor: page.NextCursor}
	}
	if len(seen) != 30 || pages > 5 {
		t.Fatalf("paged %d of 30 messages in %d pages", len(seen), pages+1)
	}
}

func TestHistoryRechecksChatBinding(t *testing.T) {
	svc, db, binding := conversationHistoryFixture(t)
	for field, next := range map[string]any{
		"user_id": "bob", "project_id": "other", "chat_id": "new-chat", "chat_version": binding.ChatVersion + 1,
	} {
		t.Run(field, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			if err := tx.Model(&conversationschema.Conversation{}).Where("id = ?", binding.SessionID).Update(field, next).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := svc.ReadConversationHistory(database.WithTx(t.Context(), tx), binding.SessionID, messageapi.ConversationHistoryRequest{}); err == nil {
				t.Fatal("history accepted a stale binding")
			}
		})
	}
}

func TestConversationHistoryRejectsForeignAndStaleScopes(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	if _, err := svc.boundSession(t.Context(), sb.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.boundSession(t.Context(), "other-run"); err == nil {
		t.Fatal("history discovery crossed a session binding")
	}
	if _, err := svc.ReadConversationHistory(t.Context(), "other-run", messageapi.ConversationHistoryRequest{}); err == nil {
		t.Fatal("foreign run accepted")
	}
	for _, cursor := range []string{"bad", strings.Repeat("x", 4097), base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"s":"another-thread","h":"m1"}`)), encodeConversationCursor(conversationCursor{Version: 1, SessionID: sb.SessionID, SnapshotID: "missing"})} {
		if _, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{Cursor: cursor}); err == nil {
			t.Fatal("foreign, malformed or stale cursor accepted")
		}
	}
	for _, req := range []messageapi.ConversationHistoryRequest{{View: "unknown"}, {Limit: -1}, {Limit: 51}} {
		if _, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, req); err == nil {
			t.Fatal("invalid page request accepted")
		}
	}
	empty, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{})
	if err != nil || len(empty.Messages) != 0 || !strings.Contains(empty.Summary, "尚无历史") {
		t.Fatalf("empty history: %+v %v", empty, err)
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Update("sandbox_id", sb.SandboxID+1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.boundSession(t.Context(), sb.SessionID); err == nil {
		t.Fatal("stale sandbox can still discover history")
	}
	if _, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{}); err == nil {
		t.Fatal("previous sandbox generation retained history access")
	}
	if _, err := New(nil, nil).ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{}); err == nil {
		t.Fatal("unavailable history accepted")
	}
}

func TestConversationHistoryKeepsToolCallsAndFailures(t *testing.T) {
	row := transcript.Message{Events: []json.RawMessage{
		json.RawMessage(`not JSON`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","toolCallId":"ignored"}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"test","title":"npm test","status":"in_progress"}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"test","status":"failed","content":[{"content":{"type":"text","text":"2 tests failed"}},{"content":{"type":"image","data":"binary must not appear"}}]}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"build","title":"npm run build","status":"completed","content":[{"content":{"type":"text","text":"long build log"}}]}}}`),
	}}
	message := conversationMessage(i18n.ZH, row)
	tools := message.ToolResults
	if len(tools) != 2 || tools[0].Title != "npm test" || tools[0].Status != "failed" || tools[0].Text != "2 tests failed" {
		t.Fatalf("failed tool keeps its output: %+v", tools)
	}
	if tools[1].Title != "npm run build" || tools[1].Status != "completed" || tools[1].Text != "" {
		t.Fatalf("successful tool keeps title and status only: %+v", tools)
	}
	if got := historyExcerpt(i18n.ZH, strings.Repeat("大", 4000), 2000, OwnHistoryTool); !strings.Contains(got, "摘录") || !strings.Contains(got, "get_history") {
		t.Fatal("large excerpts need an explicit retrieval instruction")
	}
}

func TestHistoryKeepsAttachmentOnlySteers(t *testing.T) {
	steer := json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"","fileNames":["diagram.pdf"]}}`)
	row := transcript.Message{ID: "reply:u1", Role: "assistant", Content: "看过了", Events: []json.RawMessage{steer}}
	if got := conversationMessage(i18n.ZH, row).Steers; len(got) != 1 || got[0] != "[attachments] diagram.pdf" {
		t.Fatalf("history steers = %v", got)
	}
}

func TestHistoryProvidesSteerImagesWithTheOtherAttachments(t *testing.T) {
	ref := "blob:" + strings.Repeat("a", 64)
	events := []json.RawMessage{
		json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"existing turn"}}`),
		json.RawMessage(fmt.Sprintf(`{"op":"event","data":{"type":"user_steer","imageURLs":["data:image/png;base64,AA=="],"steerAttachments":[{"name":"diagram.png","mimeType":"image/png","sizeBytes":1,"ref":%q}]}}`, ref)),
	}
	row := transcript.Message{ID: "reply", Role: "assistant", Events: events}
	message := conversationMessage(i18n.EN, row)
	if len(message.Steers) != 2 || len(message.SteerItems) != 2 || len(message.SteerItems[0].Attachments) != 0 ||
		len(message.SteerItems[1].Attachments) != 1 || message.SteerItems[1].Attachments[0].Ref != ref {
		t.Fatalf("history output lost ordered first/second steer attachments: %#v", message)
	}
	resend := selectHistoryAttachments([]transcript.Message{row})
	if len(resend) != 1 || resend[0].Ref != ref || !resend[0].History || resend[0].Data != "" {
		t.Fatalf("history did not prepare steer blob for rehydration: %#v", resend)
	}
}

func TestConversationHistoryKeepsSteersPastTheTimelineCap(t *testing.T) {
	events := []json.RawMessage{json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"keep the API stable"}}`)}
	for i := range gateway.MaxTimelineSteps {
		events = append(events, json.RawMessage(fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"ls","status":"completed"}}}`, i)))
	}
	if steers := conversationMessage(i18n.ZH, transcript.Message{Role: "assistant", Events: events}).Steers; len(steers) != 1 || steers[0] != "keep the API stable" {
		t.Fatalf("steers = %q", steers)
	}
}

func TestConversationHistoryOmitsHistoryReadThroughARunner(t *testing.T) {
	page := `{"conversationId":"c","history_version":"v1","messages":[{"content":"` + strings.Repeat("old ", 2000) + `"}]}`
	row := transcript.Message{Events: []json.RawMessage{json.RawMessage(fmt.Sprintf(
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"d","title":"DeferExecuteTool","status":"failed","content":[{"type":"content","content":{"type":"text","text":%q}}]}}}`, page))}}
	if tools := conversationMessage(i18n.ZH, row).ToolResults; len(tools) != 0 {
		t.Fatalf("truncated history page listed: %+v", tools)
	}
}

func TestConversationHistoryOmitsHistoryReads(t *testing.T) {
	for _, title := range []string{"mcp__grasp-tool__get_history", "MCP tool"} {
		row := transcript.Message{Events: []json.RawMessage{
			json.RawMessage(fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"history","title":%q}}}`, title)),
			json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"history","status":"completed","content":[{"content":{"type":"text","text":"{\"conversationId\":\"c\",\"history_version\":\"v1\",\"messages\":[{\"content\":\"nested old history must not recur\"}]}"}}]}}}`),
		}}
		if tools := conversationMessage(i18n.ZH, row).ToolResults; len(tools) != 0 {
			t.Fatalf("history read listed as a tool result: %+v", tools)
		}
	}
	grep := transcript.Message{Events: []json.RawMessage{json.RawMessage(
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"g","title":"grep","status":"completed","content":[{"type":"content","content":{"type":"text","text":"mcp/conversation_history.go: \"history_version\" ... \"messages\""}}]}}}`)}}
	if tools := conversationMessage(i18n.ZH, grep).ToolResults; len(tools) != 1 {
		t.Fatalf("a tool result that merely mentions the page keys was dropped: %+v", tools)
	}
}

func TestSteersStayWithinTheirBudget(t *testing.T) {
	steers := make([]string, 50)
	for i := range steers {
		steers[i] = strings.Repeat("补", 3000)
	}
	out := RenderSteers(i18n.ZH, steers, 4000)
	if n := len([]rune(out)); n > 4000+100 || !strings.Contains(out, "另有 49 条回合中补充未附上") {
		t.Fatalf("%d runes: %q", n, out[len(out)-200:])
	}
	if out := RenderSteers(i18n.ZH, []string{"短"}, 4000); out != "[用户·回合中补充] 短\n" {
		t.Fatalf("short steer: %q", out)
	}
}

func TestHistoryResendsNewestSteerImagesInDeliveryOrder(t *testing.T) {
	var row transcript.Message
	var refs []string
	for i := range maxHistoryAttachments + 1 {
		ref := fmt.Sprintf("blob:%064x", i+1)
		refs = append(refs, ref)
		row.Events = append(row.Events, json.RawMessage(fmt.Sprintf(
			`{"op":"event","data":{"type":"user_steer","text":"step %d","imageURLs":["image"],"steerAttachments":[{"name":"diagram.png","mimeType":"image/png","sizeBytes":1,"ref":%q}]}}`, i, ref)))
	}
	got := selectHistoryAttachments([]transcript.Message{row})
	if len(got) != maxHistoryAttachments {
		t.Fatalf("got %d attachments, want %d", len(got), maxHistoryAttachments)
	}
	for i, image := range got {
		if image.Ref != refs[i+1] {
			t.Fatalf("attachment %d has ref %q, want %q", i, image.Ref, refs[i+1])
		}
	}
}

func TestHistoryReferenceUsesCallerSnapshotAndHonorsEmptyPin(t *testing.T) {
	svc, db, active := conversationHistoryFixture(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := database.WithTx(t.Context(), tx)
	target := conversationschema.Conversation{ID: "referenced", UserID: "alice"}
	if err := tx.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.ConversationMessage{ID: "later", SessionID: target.ID, Role: messageapi.ConversationMessageRoleUser, Content: "after pin"}
	if err := tx.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ref := chatref.Reference{ID: "ref", UserID: target.UserID, Target: target.ID, Kind: chatref.ReferenceKindConversation}
	req := messageapi.ConversationHistoryRequest{View: messageapi.ConversationHistoryViewMessages}
	page, err := svc.ReadConversationReference(ctx, active.SessionID, ref, req)
	if err != nil || len(page.Messages) != 0 {
		t.Fatalf("empty pin returned later messages: %+v, %v", page, err)
	}
	req.Cursor = encodeConversationCursor(conversationCursor{Version: 2, SessionID: target.ID, RefID: ref.ID, SnapshotID: row.ID})
	if _, err := svc.ReadConversationReference(ctx, active.SessionID, ref, req); err == nil {
		t.Fatal("a cursor advanced an empty pin")
	}
	ref.Anchor = row.ID
	page, err = svc.ReadConversationReference(ctx, active.SessionID, ref, req)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Content != row.Content {
		t.Fatalf("pinned message not visible in caller transaction: %+v, %v", page, err)
	}
}
