package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/history/historytest"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func conversationHistoryFixture(t *testing.T) (*history.Service, *gorm.DB, sandboxapi.SessionBinding) {
	t.Helper()
	db := newTestDB(t)
	sb := sandboxschema.Sandbox{ID: 901, Name: "history-sandbox", Status: "running"}
	session := conversationschema.Conversation{ID: "current-generation", UserID: "alice", AgentName: "dev", SandboxID: sb.ID, Status: sessionstate.Running, Title: "订单页面"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	binding := sandboxapi.SessionBinding{SandboxID: sb.ID, SessionID: session.ID, UserID: session.UserID, AgentName: session.AgentName}
	svc := history.New(conversationrecords.NewRecords(db), func(_ context.Context, sessionID string) (sandboxapi.SessionBinding, bool) {
		return binding, sessionID == session.ID
	})
	plugintest.UseReferences(t, db, svc)
	return svc, db, binding
}

func TestContextPreambleKeepsEarlyConstraintsAndRecentFullContent(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	for i := range 42 {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("msg-%02d", i), SessionID: sb.SessionID, Role: "assistant", Content: fmt.Sprintf("进度%d", i), CreatedAt: time.Date(2026, 10, 28, 1, 0, i, 0, time.UTC)}
		if i == 0 {
			row.Role, row.Content = "user", "按钮圆角19px，金额使用人民币"
		}
		if i == 40 {
			row.Content = strings.Repeat("长回复", 1000) + "最新进度尾部必须保留"
			row.Status, row.Error = "failed", "工具异常已有结果"
		}
		if i == 41 {
			row.Role, row.Content = "user", "本轮输入只能出现一次"
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	conversation := New(db, nil, nil, nil)
	pre := conversation.contextPreamble(sb.SessionID, "msg-41", "工作区保留\n")
	for _, required := range []string{"圆角19px", "最新进度尾部必须保留", "get_history", "工具异常已有结果"} {
		if !strings.Contains(pre, required) {
			t.Fatalf("missing context %q", required)
		}
	}
	if strings.Contains(pre, "本轮输入只能出现一次") || conversation.contextPreamble("empty", "", "") != "" {
		t.Fatal("current input duplicated or empty history synthesized")
	}
}

func TestContextPreambleResendsRecentAttachments(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	rows := []conversationschema.ConversationMessage{
		{ID: "old", Role: "user", Content: "组织下语言 给我一段类似这样的", Images: []blob.PromptImage{{Ref: "blob:892fe2a4", Name: "IMG_6293.png", MimeType: "image/png", SizeBytes: 10}}},
		{ID: "big", Role: "user", Content: "大文件", Images: []blob.PromptImage{{Ref: "blob:huge", Name: "huge.pdf", MimeType: "application/pdf", SizeBytes: historytest.MaxAttachmentBytes}}},
		{ID: "now", Role: "user", Content: "你看看图片内容啊", Images: []blob.PromptImage{{Ref: "blob:current", Name: "now.png", MimeType: "image/png"}}},
	}
	for i := range rows {
		rows[i].SessionID, rows[i].CreatedAt = sb.SessionID, at.Add(time.Duration(i)*time.Second)
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	conversation := New(db, nil, nil, nil)
	pre, history, err := conversation.contextPreambleChecked(i18n.ZH, sb.SessionID, "now", "handoff\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Ref != "blob:huge" || !history[0].History {
		t.Fatalf("newest first within the byte bound: %+v", history)
	}
	if !strings.Contains(pre, "/tmp/sbx-attach/huge/") || strings.Contains(pre, "/tmp/sbx-attach/892fe2a4/") {
		t.Fatalf("local dir only for re-sent attachments: %s", pre)
	}
	if strings.Contains(pre, "blob:current") {
		t.Fatalf("current turn's attachment leaked into history: %s", pre)
	}
	if err := db.Model(&conversationschema.ConversationMessage{}).Where("id = ?", "big").Update("images", []blob.PromptImage{}).Error; err != nil {
		t.Fatal(err)
	}
	_, history, _ = conversation.contextPreambleChecked(i18n.ZH, sb.SessionID, "now", "handoff\n", "", false)
	if len(history) != 1 || history[0].Ref != "blob:892fe2a4" {
		t.Fatalf("older attachment should be re-sent once the bound allows: %+v", history)
	}
}

func TestContextPreambleReplaysSteers(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	steer := json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"顺便加上测试"}}`)
	rows := []conversationschema.ConversationMessage{
		{ID: "u1", SessionID: sb.SessionID, Role: "user", Content: "实现登录", CreatedAt: time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)},
		{ID: "reply:u1", SessionID: sb.SessionID, Role: "assistant", Content: "登录和测试都完成了", Events: []json.RawMessage{steer}, CreatedAt: time.Date(2026, 10, 28, 1, 0, 1, 0, time.UTC)},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	pre, _, err := (New(db, nil, nil, nil)).contextPreambleChecked(i18n.ZH, sb.SessionID, "", "handoff\n", "", false)
	if err != nil || !strings.Contains(pre, "[用户·回合中补充] 顺便加上测试\n[助手] 登录和测试都完成了") {
		t.Fatalf("steer missing from the preamble: %s %v", pre, err)
	}
	page, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, mcp.ConversationHistoryRequest{Language: i18n.ZH, View: "messages", Limit: 2})
	if err != nil || len(page.Messages) != 2 || page.Messages[1].ID != rows[1].ID {
		t.Fatalf("expected the persisted reply in history: %+v, %v", page, err)
	}
	if got := page.Messages[1].Steers; len(got) != 1 || got[0] != "顺便加上测试" {
		t.Fatalf("history steers = %v", got)
	}
}

func TestContextPreambleKeepsMidConversationUserCorrections(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	for i := range 30 {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("correction-%02d", i), SessionID: sb.SessionID, Role: "assistant", Content: "后续工具进度", CreatedAt: time.Date(2026, 10, 28, 1, 0, i, 0, time.UTC)}
		if i < 5 {
			row.Role = "user"
			row.Content = fmt.Sprintf("早期要求%d，使用 Vue", i)
		}
		if i == 8 {
			row.Role = "user"
			row.Content = "更正：改用 React，取消支付功能"
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	conversation := New(db, nil, nil, nil)
	pre, _, err := conversation.contextPreambleChecked(i18n.ZH, sb.SessionID, "", "handoff\n", "", false)
	if err != nil || !strings.Contains(pre, "改用 React，取消支付功能") || !strings.Contains(pre, "较新的更正优先") || !strings.Contains(pre, "较早的 18 条对话正文") {
		t.Fatalf("middle correction disappeared: %s %v", pre, err)
	}
	page, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, mcp.ConversationHistoryRequest{View: "summary", Limit: 2})
	if err != nil || !strings.Contains(page.Summary, "改用 React，取消支付功能") {
		t.Fatalf("summary lost correction: %+v %v", page, err)
	}
	var users []conversationturn.Instruction
	for i := range 20 {
		users = append(users, conversationturn.Instruction{ID: fmt.Sprint(i), Content: strings.Repeat("要求", 1000)})
	}
	ledger := historytest.RenderInstructions(i18n.ZH, users, 3000)
	if !strings.Contains(ledger, "条用户消息未装入") || !strings.Contains(ledger, "[用户要求 · 19]") {
		t.Fatalf("missing budget disclosure/latest decision: %s", ledger)
	}
}

func TestRestoredContextIsScopedAndHonorsExplicitResets(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	svc := New(db, nil, nil, nil)
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Update("context_id", "newest").Error; err != nil {
		t.Fatal(err)
	}
	for _, msg := range []conversationschema.ConversationMessage{
		{ID: "past", SessionID: sb.SessionID, ContextID: "old", Role: "user", Content: "before-new"},
		{ID: "prior", SessionID: sb.SessionID, ContextID: "newest", Role: "assistant", Content: "saved-answer"},
		{ID: "peer", SessionID: "peer", ContextID: "newest", Role: "assistant", Content: "other-chat"},
		{ID: "current", SessionID: sb.SessionID, ContextID: "newest", Role: "user", Content: "only-once"},
	} {
		if err := db.Create(&msg).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, reset := range []string{messageapi.ContextCommandNew, messageapi.ContextCommandCompact} {
		row := conversationschema.Conversation{ID: reset, SandboxID: sb.SandboxID, Status: sessionstate.Running, ContextResetPending: reset, ContextResetTurnID: "owner-" + reset}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.PrepareRestoredSessions(t.Context(), sb.SandboxID+1); err != nil {
		t.Fatal(err)
	}
	if row, err := svc.Load(sb.SessionID); err != nil || row.ContextResetPending != "" {
		t.Fatal("changed an unrelated sandbox", err)
	}
	if err := svc.PrepareRestoredSessions(t.Context(), sb.SandboxID); err != nil {
		t.Fatal(err)
	}
	row, err := svc.Load(sb.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	in := svc.buildTurnInput(sb.SessionID, &conversationTurn{ID: "current", Text: "only-once"}, nil, conversationTurnPrep{row: row})
	if in.Err != nil || !in.ResetContext || !strings.Contains(in.Prompt, "saved-answer") || strings.Count(in.Prompt, "only-once") != 1 || strings.Contains(in.Prompt, "other-chat") || strings.Contains(in.Prompt, "before-new") {
		t.Fatalf("restored input %q, error %v", in.Prompt, in.Err)
	}
	for _, reset := range []string{messageapi.ContextCommandNew, messageapi.ContextCommandCompact} {
		if r, err := svc.Load(reset); err != nil || r.ContextResetPending != reset || r.ContextResetTurnID != "owner-"+reset {
			t.Fatalf("lost pending %s", reset)
		}
	}
}
