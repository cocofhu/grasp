package session

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/history/historytest"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

// conversationContextSnapshot renders every piece of text a Conversation Agent receives as
// context in language l, so a wording change in any of them shows up as a
// golden diff. User and assistant content follows l too: English output may
// then contain no Chinese at all, and equal lengths keep every budget branch.
func conversationContextSnapshot(t *testing.T, l i18n.Tag) map[string]string {
	t.Helper()
	say := func(zh, en string) string {
		if l == i18n.EN {
			return en
		}
		return zh
	}
	svc, db, sb := conversationHistoryFixture(t)
	title := say("订单页面", "Order page")
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Update("title", title).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 28, 9, 0, 0, 0, time.Local)
	steers := []json.RawMessage{
		json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"` + say("顺便加上测试", "also add tests") + `"}}`),
		json.RawMessage(`{"op":"event","data":{"type":"user_steer","text":"` + strings.Repeat(say("补充", "ad"), 1200) + `"}}`),
	}
	tools := []json.RawMessage{
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"npm test","status":"in_progress"}}}`),
		json.RawMessage(`{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"failed","content":[{"content":{"type":"text","text":"2 tests failed"}}]}}}`),
	}
	refs := []chatref.Reference{
		{ID: "ref-s", Kind: chatref.ReferenceKindConversation, Target: "other", Title: say("支付会话", "Payments")},
		{ID: "ref-a", Kind: chatref.ReferenceKindArtifact, Target: "art-1", Title: say("需求文档", "Spec"), Anchor: "3"},
		{ID: "ref-g", Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#7", URL: "https://github.com/acme/web/issues/7"},
		{ID: "ref-x", Kind: chatref.ReferenceKindConversation, Target: "gone", Title: say("已删会话", "Deleted chat")},
	}
	rows := []conversationschema.ConversationMessage{
		{ID: "u0", Role: "user", Content: say("按钮圆角 19px，金额使用人民币", "Buttons use a 19px radius, prices in CNY"), References: refs},
		{ID: "a0", Role: "assistant", Content: say("已完成首页", "Home page done")},
		{ID: "u1", Role: "user", Content: say("改用蓝色主题", "Switch to the blue theme"), Images: []blob.PromptImage{{Ref: "blob:img1", Name: "mock.png", MimeType: "image/png", SizeBytes: 10}}},
	}
	for i := range 8 {
		rows = append(rows, conversationschema.ConversationMessage{ID: fmt.Sprintf("f%d", i), Role: "assistant", Content: fmt.Sprintf(say("进度 %d", "Progress %d"), i)})
	}
	rows = append(rows,
		conversationschema.ConversationMessage{ID: "u3", Role: "user", Content: say("附上设计稿", "Design attached"), Images: []blob.PromptImage{{Ref: "blob:big", Name: "design.pdf", MimeType: "application/pdf", SizeBytes: historytest.MaxAttachmentBytes}}},
		conversationschema.ConversationMessage{ID: "a2", Role: "assistant", Content: strings.Repeat(say("旧回复", "old"), 3000)},
		conversationschema.ConversationMessage{ID: "a1", Role: "assistant", Content: strings.Repeat(say("长回复", "lng"), 3000) + say("尾部", "end"), Events: append(append([]json.RawMessage{}, steers...), tools...),
			Status: "failed", Error: say("工具异常", "tool error")},
		conversationschema.ConversationMessage{ID: "u2", Role: "user", Content: say("本轮输入", "this turn")},
	)
	for i := range rows {
		rows[i].SessionID, rows[i].CreatedAt = sb.SessionID, at.Add(time.Duration(i)*time.Second)
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	conversation := New(db, nil, nil, nil)
	plugintest.UseReferences(t, db, conversation.References)
	out := map[string]string{}
	render := func(name string, compact bool) {
		text, _, err := conversation.contextPreambleChecked(l, sb.SessionID, "u2", "<header>\n", "", compact)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = text
	}
	render("preamble", false)
	render("preamble_compact", true)

	page, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "summary", Language: l})
	if err != nil {
		t.Fatal(err)
	}
	out["summary"] = page.Summary
	ledger := make([]conversationturn.Instruction, 12)
	for i := range ledger {
		ledger[i] = conversationturn.Instruction{ID: fmt.Sprintf("l%02d", i), Content: strings.Repeat(say("约束", "rq"), 150)}
	}
	out["summary_ledger_overflow"] = historytest.RenderSummary(l, title, ledger)
	out["summary_empty"] = emptySummary(t, l, title, "")
	out["summary_new_context"] = emptySummary(t, l, title, "ctx-2")
	out["steers_overflow"] = historytest.RenderSteers(l, []string{say("第一条补充", "first addition"), strings.Repeat(say("长", "x"), 300), say("第三条", "third")}, 200)

	other := conversationschema.Conversation{ID: "other", UserID: "alice", Title: say("支付会话", "Payments")}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	anchor := conversationschema.ConversationMessage{ID: "o1", SessionID: "other", Role: "user", Content: say("支付走微信", "Pay with WeChat"), CreatedAt: at}
	if err := db.Create(&anchor).Error; err != nil {
		t.Fatal(err)
	}
	long := conversationschema.Conversation{ID: "long", UserID: "alice", Title: say("长会话", "Long")}
	if err := db.Create(&long).Error; err != nil {
		t.Fatal(err)
	}
	for i, content := range []string{say("早期要求", "early asks"), say("中期要求", "middle ask"), strings.Repeat(say("细", "d"), 3000)} {
		row := conversationschema.ConversationMessage{ID: fmt.Sprintf("long-session-message-%02d-0123456789abcdef", i), SessionID: "long", Role: "user", Content: content, CreatedAt: at.Add(time.Duration(i) * time.Second)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	block := []chatref.Reference{
		{ID: "r1", Kind: chatref.ReferenceKindConversation, Target: "other", Title: say("支付会话", "Payments"), Anchor: "o1", Messages: 1, CreatedAt: at},
		{ID: "r2", Kind: chatref.ReferenceKindConversation, Target: "empty", Title: say("空会话", "Empty")},
		{ID: "r3", Kind: chatref.ReferenceKindConversation, Title: say("旧会话", "Old"), Error: chatref.ReferenceErrorDeleted},
		{ID: "r4", Kind: chatref.ReferenceKindConversation, Title: say("忙会话", "Busy"), Error: "snapshot_unavailable"},
		{ID: "r5", Kind: chatref.ReferenceKindArtifact, Title: say("需求文档", "Spec"), Anchor: "3"},
		{ID: "r6", Kind: chatref.ReferenceKindArtifact, Title: say("旧产物", "Old artifact"), Error: chatref.ReferenceErrorDeleted},
		{ID: "r7", Kind: chatref.ReferenceKindArtifact, Title: say("锁定产物", "Locked artifact"), Error: "snapshot_unavailable"},
		{ID: "r8", Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#7", Title: say("登录失败", "Login fails"), URL: "https://github.com/acme/web/issues/7"},
		{ID: "r9", Kind: chatref.ReferenceKindGitHubPR, Target: "acme/web#8", Title: say("修复登录", "Fix login"), URL: "https://github.com/acme/web/pull/8"},
		{ID: "r10", Kind: chatref.ReferenceKindGitHubDiscussion, Target: "acme/web#9", Access: chatref.ReferenceAccessDenied, Error: string(gitref.GitHubForbidden)},
		// Pinned before denial codes were stored: the message passes through.
		{ID: "r11", Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#10", Access: chatref.ReferenceAccessDenied, Error: say("GitHub 404：仓库不可见或编号不存在", "GitHub 404")},
		{ID: "r12", Kind: chatref.ReferenceKindConversation, Target: "long", Title: say("长会话", "Long"), Anchor: "long-session-message-02-0123456789abcdef", Messages: 3},
	}
	out["reference_block"] = conversation.References.RenderBlock(l, block)
	full := []chatref.Reference{{ID: "big", Kind: chatref.ReferenceKindConversation, Target: "other", Title: strings.Repeat(say("长", "x"), references.BlockBudget), Anchor: "o1"}}
	out["reference_block_full"] = conversation.References.RenderBlock(l, full)
	out["turn_texts"] = strings.Join(conversationTurnTexts(l), "\n---\n")
	out["tool_errors"] = strings.Join(historyToolErrors(t, l, svc, db), "\n")
	return out
}

func emptySummary(t *testing.T, l i18n.Tag, title, contextID string) string {
	t.Helper()
	svc, db, sb := conversationHistoryFixture(t)
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", sb.SessionID).Updates(map[string]any{"title": title, "context_id": contextID}).Error; err != nil {
		t.Fatal(err)
	}
	page, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "summary", Language: l})
	if err != nil {
		t.Fatal(err)
	}
	return page.Summary
}

func conversationTurnTexts(l i18n.Tag) []string {
	var out []string
	for _, key := range []i18n.Key{agentloopmsg.ConversationCompactHeader, agentloopmsg.ConversationTurnLabel} {
		out = append(out, i18n.Text(l, key, nil))
	}
	return out
}

func historyToolErrors(t *testing.T, l i18n.Tag, svc *history.Service, db *gorm.DB) []string {
	t.Helper()
	var out []string
	_, err := (&history.Service{}).ReadConversationHistory(t.Context(), "x", messageapi.ConversationHistoryRequest{Language: l})
	out = append(out, err.Error())
	reader := plugintest.WithHistory(t, db, plugintest.NodeInputs{}, svc).Reader()
	seedConversationMessages(t, db, "current-generation", time.Now(), conversationschema.ConversationMessage{
		ID: "invalid", Role: messageapi.ConversationMessageRoleUser,
		References: []chatref.Reference{{ID: "ref-invalid", Kind: chatref.ReferenceKindArtifact, Target: "missing"}},
	})
	for _, id := range []string{"ref-invalid", "ref-a", "ref-x"} {
		_, err = reader.ReadAttached(t.Context(), "current-generation", id, messageapi.ConversationHistoryRequest{View: "summary", Language: l})
		if err == nil {
			t.Fatalf("unexpectedly read %s", id)
		}
		out = append(out, err.Error())
	}
	return out
}

// Chinese must stay byte-identical to the text the platform sent before the
// catalog existed. English must contain no Chinese.
func TestConversationContextTextMatchesGolden(t *testing.T) {
	plugintest.Requires(t, "reference")
	for _, l := range i18n.Supported {
		for name, got := range conversationContextSnapshot(t, l) {
			if l == i18n.EN && strings.ContainsFunc(got, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Errorf("en %s contains Chinese:\n%s", name, got)
			}
			checkGolden(t, filepath.Join("testdata", "conversation_context", string(l), name+".txt"), got)
		}
	}
}

func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n%s", path, got)
	}
}
