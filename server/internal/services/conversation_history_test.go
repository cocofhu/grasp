package services

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"gorm.io/gorm"
)

func conversationHistoryFixture(t *testing.T) (*ConversationHistoryService, *gorm.DB, models.Sandbox) {
	t.Helper()
	db := newTestDB(t)
	sb := models.Sandbox{ID: 901, Name: "history-sandbox", RunID: "current-generation", ThreadID: "current-thread", Profile: "dev", Purpose: models.SandboxPurposeSolo, Status: "running"}
	session := models.SoloSession{ID: sb.ThreadID, UserID: "alice", AgentName: sb.Profile, SandboxID: sb.ID, Status: models.SoloStatusRunning, Title: "订单页面"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewConversationHistoryService(db, func(runID string) (sandboxapi.PreviewBinding, bool) {
		return sandboxapi.PreviewBinding{ID: sb.ID, RunID: sb.RunID, ThreadID: sb.ThreadID, Profile: sb.Profile, Solo: sb.Purpose == models.SandboxPurposeSolo}, runID == sb.RunID
	})
	return svc, db, sb
}

func TestConversationHistoryPagesOriginalMessagesWithinSnapshot(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	for i := 1; i <= 6; i++ {
		row := models.SoloMessage{ID: fmt.Sprintf("m%d", i), SessionID: sb.ThreadID, Role: "user", Content: fmt.Sprintf("要求%d", i), CreatedAt: at.Add(time.Duration(i) * time.Second)}
		if i == 6 {
			row.Content = strings.Repeat("完整原文", 1000)
			row.Images = []models.PromptImage{{Data: "inline bytes must not leak", Ref: "blob:attachment", Name: "screen.png", MimeType: "image/png"}}
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{View: "messages", Limit: 2})
	// m6 alone fills the page budget; it is never cut.
	if err != nil || len(first.Messages) != 1 || first.Messages[0].ID != "m6" || !first.HasMore {
		t.Fatalf("first page: %+v %v", first, err)
	}
	if len([]rune(first.Messages[0].Content)) != 4000 || first.Messages[0].Images[0].Data != "" || first.Messages[0].Images[0].Ref != "blob:attachment" {
		t.Fatal("message truncated or inline image exposed")
	}
	if err := db.Create(&models.SoloMessage{ID: "m7", SessionID: sb.ThreadID, Role: "assistant", Content: "new after snapshot", CreatedAt: at.Add(time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	second, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{View: "messages", Limit: 2, Cursor: first.NextCursor})
	if err != nil || second.HistoryVersion != first.HistoryVersion || len(second.Messages) != 2 || second.Messages[0].ID != "m4" || second.Messages[1].ID != "m5" {
		t.Fatalf("second page drifted: %+v %v", second, err)
	}
	last, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{View: "summary", Limit: 3, Cursor: second.NextCursor})
	if err != nil || last.HasMore || last.NextCursor != "" || last.Messages[0].ID != "m1" || !strings.Contains(last.Summary, "范围 m1 至 m5") {
		t.Fatalf("last page: %+v %v", last, err)
	}
}

func TestConversationHistoryPagesFitTheBudget(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	output := strings.Repeat("测试输出", 1000)
	for i := 1; i <= 30; i++ {
		row := models.SoloMessage{ID: fmt.Sprintf("m%02d", i), SessionID: sb.ThreadID, Role: "assistant", Content: fmt.Sprintf("第%d轮完成", i), CreatedAt: at.Add(time.Duration(i) * time.Second)}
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
	req := mcp.ConversationHistoryRequest{View: "summary", Limit: 50}
	pages := 0
	for ; ; pages++ {
		page, err := svc.ReadConversationHistory(sb.RunID, req)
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
		req = mcp.ConversationHistoryRequest{View: "messages", Limit: 50, Cursor: page.NextCursor}
	}
	if len(seen) != 30 || pages > 5 {
		t.Fatalf("paged %d of 30 messages in %d pages", len(seen), pages+1)
	}
}

func TestConversationHistoryRejectsForeignAndStaleScopes(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	if _, err := svc.ReadConversationHistory("other-run", mcp.ConversationHistoryRequest{}); err == nil {
		t.Fatal("foreign run accepted")
	}
	for _, cursor := range []string{"bad", strings.Repeat("x", 4097), base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"s":"another-thread","h":"m1"}`)), encodeConversationCursor(conversationCursor{Version: 1, SessionID: sb.ThreadID, SnapshotID: "missing"})} {
		if _, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{Cursor: cursor}); err == nil {
			t.Fatal("foreign, malformed or stale cursor accepted")
		}
	}
	for _, req := range []mcp.ConversationHistoryRequest{{View: "unknown"}, {Limit: -1}, {Limit: 51}} {
		if _, err := svc.ReadConversationHistory(sb.RunID, req); err == nil {
			t.Fatal("invalid page request accepted")
		}
	}
	empty, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{})
	if err != nil || len(empty.Messages) != 0 || !strings.Contains(empty.Summary, "尚无历史") {
		t.Fatalf("empty history: %+v %v", empty, err)
	}
	if err := db.Model(&models.SoloSession{}).Where("id = ?", sb.ThreadID).Update("sandbox_id", sb.ID+1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{}); err == nil {
		t.Fatal("previous sandbox generation retained history access")
	}
	if _, err := NewConversationHistoryService(nil, nil).ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{}); err == nil {
		t.Fatal("unavailable history accepted")
	}
}

func TestContextPreambleKeepsEarlyConstraintsAndRecentFullContent(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	for i := 0; i < 42; i++ {
		row := models.SoloMessage{ID: fmt.Sprintf("msg-%02d", i), SessionID: sb.ThreadID, Role: "assistant", Content: fmt.Sprintf("进度%d", i), CreatedAt: time.Date(2026, 10, 28, 1, 0, i, 0, time.UTC)}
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
	solo := &SoloService{soloRows: soloRows{db: db}}
	pre := solo.contextPreamble(sb.ThreadID, "msg-41", "工作区保留\n")
	for _, required := range []string{"圆角19px", "最新进度尾部必须保留", "get_history", "工具异常已有结果"} {
		if !strings.Contains(pre, required) {
			t.Fatalf("missing context %q", required)
		}
	}
	if strings.Contains(pre, "本轮输入只能出现一次") || solo.contextPreamble("empty", "", "") != "" {
		t.Fatal("current input duplicated or empty history synthesized")
	}
}

func TestContextPreambleResendsRecentAttachments(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	at := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	rows := []models.SoloMessage{
		{ID: "old", Role: "user", Content: "组织下语言 给我一段类似这样的", Images: []models.PromptImage{{Ref: "blob:892fe2a4", Name: "IMG_6293.png", MimeType: "image/png", SizeBytes: 10}}},
		{ID: "big", Role: "user", Content: "大文件", Images: []models.PromptImage{{Ref: "blob:huge", Name: "huge.pdf", MimeType: "application/pdf", SizeBytes: maxHistoryAttachmentBytes}}},
		{ID: "now", Role: "user", Content: "你看看图片内容啊", Images: []models.PromptImage{{Ref: "blob:current", Name: "now.png", MimeType: "image/png"}}},
	}
	for i := range rows {
		rows[i].SessionID, rows[i].CreatedAt = sb.ThreadID, at.Add(time.Duration(i)*time.Second)
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	solo := &SoloService{soloRows: soloRows{db: db}}
	pre, history, err := solo.contextPreambleChecked(lang.ZH, sb.ThreadID, "now", "handoff\n", "", false)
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
	if err := db.Model(&models.SoloMessage{}).Where("id = ?", "big").Update("images", []models.PromptImage{}).Error; err != nil {
		t.Fatal(err)
	}
	_, history, _ = solo.contextPreambleChecked(lang.ZH, sb.ThreadID, "now", "handoff\n", "", false)
	if len(history) != 1 || history[0].Ref != "blob:892fe2a4" {
		t.Fatalf("older attachment should be re-sent once the bound allows: %+v", history)
	}
}

func TestConversationHistoryKeepsToolCallsAndFailures(t *testing.T) {
	row := models.SoloMessage{Events: []json.RawMessage{
		json.RawMessage(`not JSON`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_thought_chunk","toolCallId":"ignored"}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"test","title":"npm test","status":"in_progress"}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"test","status":"failed","content":[{"content":{"type":"text","text":"2 tests failed"}},{"content":{"type":"image","data":"binary must not appear"}}]}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"build","title":"npm run build","status":"completed","content":[{"content":{"type":"text","text":"long build log"}}]}}}`),
	}}
	message := conversationMessage(lang.ZH, row)
	tools := message.ToolResults
	if len(tools) != 2 || tools[0].Title != "npm test" || tools[0].Status != "failed" || tools[0].Text != "2 tests failed" {
		t.Fatalf("failed tool keeps its output: %+v", tools)
	}
	if tools[1].Title != "npm run build" || tools[1].Status != "completed" || tools[1].Text != "" {
		t.Fatalf("successful tool keeps title and status only: %+v", tools)
	}
	if got := historyExcerpt(lang.ZH, strings.Repeat("大", 4000), 2000, ownHistoryTool); !strings.Contains(got, "摘录") || !strings.Contains(got, "get_history") {
		t.Fatal("large excerpts need an explicit retrieval instruction")
	}
}

func TestContextPreambleReplaysSteers(t *testing.T) {
	_, db, sb := conversationHistoryFixture(t)
	steer := json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"顺便加上测试"}}`)
	rows := []models.SoloMessage{
		{ID: "u1", SessionID: sb.ThreadID, Role: "user", Content: "实现登录", CreatedAt: time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)},
		{ID: "reply:u1", SessionID: sb.ThreadID, Role: "assistant", Content: "登录和测试都完成了", Events: []json.RawMessage{steer}, CreatedAt: time.Date(2026, 10, 28, 1, 0, 1, 0, time.UTC)},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	pre, _, err := (&SoloService{soloRows: soloRows{db: db}}).contextPreambleChecked(lang.ZH, sb.ThreadID, "", "handoff\n", "", false)
	if err != nil || !strings.Contains(pre, "[用户·回合中补充] 顺便加上测试\n[助手] 登录和测试都完成了") {
		t.Fatalf("steer missing from the preamble: %s %v", pre, err)
	}
	if got := conversationMessage(lang.ZH, rows[1]).Steers; len(got) != 1 || got[0] != "顺便加上测试" {
		t.Fatalf("history steers = %v", got)
	}
}

func TestHistoryKeepsAttachmentOnlySteers(t *testing.T) {
	steer := json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"","fileNames":["diagram.pdf"]}}`)
	row := models.SoloMessage{ID: "reply:u1", Role: "assistant", Content: "看过了", Events: []json.RawMessage{steer}}
	if got := conversationMessage(lang.ZH, row).Steers; len(got) != 1 || got[0] != "[附件] diagram.pdf" {
		t.Fatalf("history steers = %v", got)
	}
}

func TestContextPreambleKeepsMidConversationUserCorrections(t *testing.T) {
	svc, db, sb := conversationHistoryFixture(t)
	for i := 0; i < 30; i++ {
		row := models.SoloMessage{ID: fmt.Sprintf("correction-%02d", i), SessionID: sb.ThreadID, Role: "assistant", Content: "后续工具进度", CreatedAt: time.Date(2026, 10, 28, 1, 0, i, 0, time.UTC)}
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
	solo := &SoloService{soloRows: soloRows{db: db}}
	pre, _, err := solo.contextPreambleChecked(lang.ZH, sb.ThreadID, "", "handoff\n", "", false)
	if err != nil || !strings.Contains(pre, "改用 React，取消支付功能") || !strings.Contains(pre, "较新的更正优先") || !strings.Contains(pre, "较早的 18 条对话正文") {
		t.Fatalf("middle correction disappeared: %s %v", pre, err)
	}
	page, err := svc.ReadConversationHistory(sb.RunID, mcp.ConversationHistoryRequest{View: "summary", Limit: 2})
	if err != nil || !strings.Contains(page.Summary, "改用 React，取消支付功能") {
		t.Fatalf("summary lost correction: %+v %v", page, err)
	}
	var users []models.SoloMessage
	for i := 0; i < 20; i++ {
		users = append(users, models.SoloMessage{ID: fmt.Sprint(i), Content: strings.Repeat("要求", 1000)})
	}
	ledger := renderUserInstructions(lang.ZH, soloInstructions(users), 3000, ownHistoryTool)
	if !strings.Contains(ledger, "条用户消息未装入") || !strings.Contains(ledger, "[用户要求 · 19]") {
		t.Fatalf("missing budget disclosure/latest decision: %s", ledger)
	}
}

func TestConversationHistoryKeepsSteersPastTheTimelineCap(t *testing.T) {
	events := []json.RawMessage{json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"keep the API stable"}}`)}
	for i := range sandbox.MaxTimelineSteps {
		events = append(events, json.RawMessage(fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t%d","title":"ls","status":"completed"}}}`, i)))
	}
	if steers := conversationMessage(lang.ZH, models.SoloMessage{Role: "assistant", Events: events}).Steers; len(steers) != 1 || steers[0] != "keep the API stable" {
		t.Fatalf("steers = %q", steers)
	}
}

func TestConversationHistoryOmitsHistoryReadThroughARunner(t *testing.T) {
	page := `{"conversationId":"c","history_version":"v1","messages":[{"content":"` + strings.Repeat("old ", 2000) + `"}]}`
	row := models.SoloMessage{Events: []json.RawMessage{json.RawMessage(fmt.Sprintf(
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"d","title":"DeferExecuteTool","status":"failed","content":[{"type":"content","content":{"type":"text","text":%q}}]}}}`, page))}}
	if tools := conversationMessage(lang.ZH, row).ToolResults; len(tools) != 0 {
		t.Fatalf("truncated history page listed: %+v", tools)
	}
}

func TestConversationHistoryOmitsHistoryReads(t *testing.T) {
	for _, title := range []string{"mcp__grasp-tool__get_history", "MCP tool"} {
		row := models.SoloMessage{Events: []json.RawMessage{
			json.RawMessage(fmt.Sprintf(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"history","title":%q}}}`, title)),
			json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"history","status":"completed","content":[{"content":{"type":"text","text":"{\"conversationId\":\"c\",\"history_version\":\"v1\",\"messages\":[{\"content\":\"nested old history must not recur\"}]}"}}]}}}`),
		}}
		if tools := conversationMessage(lang.ZH, row).ToolResults; len(tools) != 0 {
			t.Fatalf("history read listed as a tool result: %+v", tools)
		}
	}
	grep := models.SoloMessage{Events: []json.RawMessage{json.RawMessage(
		`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"g","title":"grep","status":"completed","content":[{"type":"content","content":{"type":"text","text":"mcp/conversation_history.go: \"history_version\" ... \"messages\""}}]}}}`)}}
	if tools := conversationMessage(lang.ZH, grep).ToolResults; len(tools) != 1 {
		t.Fatalf("a tool result that merely mentions the page keys was dropped: %+v", tools)
	}
}

func TestSteersStayWithinTheirBudget(t *testing.T) {
	steers := make([]string, 50)
	for i := range steers {
		steers[i] = strings.Repeat("补", 3000)
	}
	out := renderSteers(lang.ZH, steers, 4000)
	if n := len([]rune(out)); n > 4000+100 || !strings.Contains(out, "另有 49 条回合中补充未附上") {
		t.Fatalf("%d runes: %q", n, out[len(out)-200:])
	}
	if out := renderSteers(lang.ZH, []string{"短"}, 4000); out != "[用户·回合中补充] 短\n" {
		t.Fatalf("short steer: %q", out)
	}
}
