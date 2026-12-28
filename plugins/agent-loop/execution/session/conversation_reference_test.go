package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/repositories/repositorytest"
)

func seedConversationMessages(t *testing.T, db *gorm.DB, sessionID string, at time.Time, rows ...conversationschema.ConversationMessage) {
	t.Helper()
	for i := range rows {
		rows[i].SessionID = sessionID
		if rows[i].CreatedAt.IsZero() {
			rows[i].CreatedAt = at.Add(time.Duration(i) * time.Second)
		}
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadReferenceUsesPinnedSnapshotAndOwnCursor(t *testing.T) {
	plugintest.Requires(t, "reference")
	svc, db, sb := conversationHistoryFixture(t)
	reader := plugintest.WithHistory(t, db, plugintest.NodeInputs{}, svc).Reader()
	at := time.Date(2026, 10, 28, 1, 0, 0, 0, time.UTC)
	for _, s := range []conversationschema.Conversation{
		{ID: "other", UserID: "alice", Title: "登录重构", Status: sessionstate.Closed},
		{ID: "empty", UserID: "alice", Title: "空会话", Status: sessionstate.Closed},
		{ID: "bobs", UserID: "bob", Title: "别人的", Status: sessionstate.Running},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedConversationMessages(t, db, "other", at,
		conversationschema.ConversationMessage{ID: "o1", Role: "user", Content: "要求：保留圆角"},
		conversationschema.ConversationMessage{ID: "o2", Role: "assistant", Content: "好的"},
		conversationschema.ConversationMessage{ID: "o3", Role: "user", Content: "再改成直角"},
		conversationschema.ConversationMessage{ID: "o4", Role: "user", Content: "引用之后的新消息"},
	)
	refs := []chatref.Reference{
		{ID: "ref-conversation", Kind: chatref.ReferenceKindConversation, Target: "other", Title: "登录重构", Anchor: "o3", Messages: 3},
		{ID: "ref-empty", Kind: chatref.ReferenceKindConversation, Target: "empty", Title: "空会话"},
		{ID: "ref-gh", Kind: chatref.ReferenceKindGitHubPR, Target: "acme/web#7"},
		{ID: "ref-bob", Kind: chatref.ReferenceKindConversation, Target: "bobs", Anchor: "b1"},
		{ID: "ref_%", Kind: chatref.ReferenceKindConversation, Target: "other"},
	}
	seedConversationMessages(t, db, sb.SessionID, at, conversationschema.ConversationMessage{ID: "c1", Role: "user", Content: "看 @登录重构", References: refs})
	// A non-user row naming the ref must not attach it.
	seedConversationMessages(t, db, sb.SessionID, at.Add(time.Minute), conversationschema.ConversationMessage{ID: "c2", Role: "assistant", Content: "x", References: []chatref.Reference{{ID: "ref-fake", Kind: chatref.ReferenceKindConversation, Target: "other"}}})

	if !plugintest.Selected("reference/conversation") {
		_, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-conversation", messageapi.ConversationHistoryRequest{})
		if !errors.Is(err, conversationapi.ErrReferenceTargetNotFound) {
			t.Fatalf("unselected conversation handle: %v", err)
		}
		return
	}
	first, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-conversation", messageapi.ConversationHistoryRequest{View: "messages", Limit: 2})
	if err != nil || first.Ref != "ref-conversation" || first.ConversationID != "other" || len(first.Messages) != 2 || first.Messages[1].ID != "o3" || !first.HasMore {
		t.Fatalf("first page: %+v %v", first, err)
	}
	second, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-conversation", messageapi.ConversationHistoryRequest{View: "summary", Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Messages) != 1 || second.Messages[0].ID != "o1" || !strings.Contains(second.Summary, "保留圆角") || strings.Contains(second.Summary, "新消息") {
		t.Fatalf("second page leaked past the anchor: %+v %v", second, err)
	}
	if _, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-empty", messageapi.ConversationHistoryRequest{Cursor: first.NextCursor}); err == nil {
		t.Fatal("cursor reused across references")
	}
	own, _ := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{View: "messages", Limit: 1})
	if _, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-conversation", messageapi.ConversationHistoryRequest{Cursor: own.HistoryVersion}); err == nil {
		t.Fatal("v1 history cursor accepted for a reference")
	}
	if _, err := svc.ReadConversationHistory(t.Context(), sb.SessionID, messageapi.ConversationHistoryRequest{Cursor: first.NextCursor}); err == nil {
		t.Fatal("reference cursor accepted for own history")
	}
	if empty, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-empty", messageapi.ConversationHistoryRequest{}); err != nil || len(empty.Messages) != 0 || !strings.Contains(empty.Summary, "尚无历史") {
		t.Fatalf("empty reference: %+v %v", empty, err)
	}
	var hint *chatref.ReferenceHintError
	_, githubErr := reader.ReadAttached(t.Context(), sb.SessionID, "ref-gh", messageapi.ConversationHistoryRequest{})
	if plugintest.Selected("reference/github") {
		if !errors.As(githubErr, &hint) || !strings.Contains(hint.Hint, "gh pr view 7") {
			t.Fatalf("github hint: %v", githubErr)
		}
	} else if githubErr == nil || errors.As(githubErr, &hint) {
		t.Fatalf("unselected GitHub handle resolved: %v", githubErr)
	}
	for _, ref := range []string{"ref-bob", "ref-fake", "ref-missing", "", "ref"} {
		if _, err := reader.ReadAttached(t.Context(), sb.SessionID, ref, messageapi.ConversationHistoryRequest{}); err == nil {
			t.Fatalf("%q readable", ref)
		}
	}
	if _, err := reader.ReadAttached(t.Context(), "other-run", "ref-conversation", messageapi.ConversationHistoryRequest{}); err == nil {
		t.Fatal("foreign run")
	}
	// A deleted target stops being readable even with a valid handle.
	db.Delete(&conversationschema.Conversation{ID: "other"})
	if _, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-conversation", messageapi.ConversationHistoryRequest{}); err == nil || !strings.Contains(err.Error(), "已被删除") {
		t.Fatalf("deleted target: %v", err)
	}
	// Closed or idle sessions still serve their history to references.
	db.Model(&conversationschema.Conversation{}).Where("id = ?", "empty").Update("status", sessionstate.Closed)
	if _, err := reader.ReadAttached(t.Context(), sb.SessionID, "ref-empty", messageapi.ConversationHistoryRequest{}); err != nil {
		t.Fatalf("closed target: %v", err)
	}
}

func TestPastedDiscussionReferenceWithoutRepositoryCredentials(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, _, _, _, _ := referenceFixture(t)
	const link = "https://github.com/acme/web/discussions/42"
	refs, err := prepareFixtureReferences(conversation, context.Background(), chatref.ReferenceScope{UserID: "alice"}, []chatref.ReferenceInput{
		{Kind: string(chatref.ReferenceKindGitHubDiscussion), Target: link + "#discussioncomment-7"},
	})
	if !plugintest.Selected("reference/github") {
		requireReferenceError(t, err, "reference_kind_invalid")
		return
	}
	if err != nil || len(refs) != 1 || refs[0].Kind != chatref.ReferenceKindGitHubDiscussion ||
		refs[0].Target != "acme/web#42" || refs[0].URL != link || refs[0].Access != chatref.ReferenceAccessUnchecked {
		t.Fatalf("prepared Discussion: %+v %v", refs, err)
	}
	block := conversation.References.RenderBlock(i18n.ZH, refs)
	if !strings.Contains(block, `read-github-discussion.py" `+link) || strings.Contains(block, "/issues/") {
		t.Fatalf("Discussion reference block: %s", block)
	}
}

func referenceFixture(t *testing.T) (*Service, *gorm.DB, *codehostingtest.GitHub, string, plugintest.Assembly) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	conversation, _, _, db := newConversationFixture(t, port, 3)
	gh, srv := codehostingtest.NewGitHub(t)
	plugins := plugintest.UseGitHub(t, db, srv.URL, srv.Client(), conversation.References)
	p, err := conversation.repositories.Create(repositoryapi.Input{Name: "web", RepoURL: "https://github.com/acme/web.git", DefaultBranch: "main"}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{AgentName: "agentA", ProjectID: testProject(t, conversation, []reporef.RepoChoice{{RepositoryID: p.ID}})})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") })
	waitFor(t, "running session", func() bool {
		row, err := conversation.Require(view.ID, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	return conversation, db, gh, view.ID, plugins
}

func TestConversationSendPinsReferencesWhenTheTurnBegins(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, _, id, _ := referenceFixture(t)
	at := time.Now().Add(-time.Hour)
	for _, s := range []conversationschema.Conversation{
		{ID: "older", UserID: "alice", Title: "登录重构", Status: sessionstate.Closed},
		{ID: "bobs", UserID: "bob", Title: "别人的", Status: sessionstate.Closed},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedConversationMessages(t, db, "older", at, conversationschema.ConversationMessage{ID: "x1", Role: "user", Content: "要求：保留圆角"})

	refs := []chatref.ReferenceInput{
		{Kind: "conversation", Target: "older"},
		{Kind: "github_issue", Target: "https://github.com/acme/web/pull/7"},
		{Kind: "github_pr", Target: "acme/web#7"},
		{Kind: "github_issue", Target: "acme/secret#1"},
		{Kind: "github_issue", Target: "acme/down#1"},
	}
	if !plugintest.Selected("reference/conversation") || !plugintest.Selected("reference/github") {
		// A mixed submission must fail atomically if either source is absent.
		_, err := conversation.SendWithReferences(id, "alice", "mixed", nil, refs)
		requireReferenceError(t, err, "reference_kind_invalid")
		if msgs, err := conversation.Messages(id, "alice"); err != nil || len(msgs) != 0 {
			t.Fatalf("partially accepted mixed references: %+v %v", msgs, err)
		}
		return
	}
	assertInvalidReferences(t, conversation, id)
	gate := newGateChat(true)
	conversation.SetChatterForTest(gate)
	if _, err := conversation.SendWithReferences(id, "alice", "第一轮", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-gate.start
	if _, err := conversation.SendWithReferences(id, "alice", "参考 @登录重构 和 @#7", nil, refs); err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.SendWithReferences(id, "alice", "", nil, []chatref.ReferenceInput{{Kind: "conversation", Target: "older"}}); err != nil {
		t.Fatal(err)
	}
	// Written after the send but before the queued turn begins: the pin includes it.
	seedConversationMessages(t, db, "older", time.Now(), conversationschema.ConversationMessage{ID: "x2", Role: "user", Content: "改成直角"})
	close(gate.goOn)

	var msgs []conversationschema.ConversationMessage
	waitFor(t, "queued turns", func() bool {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		return len(gate.prompts) == 3
	})
	waitFor(t, "user messages", func() bool {
		msgs, _ = conversation.Messages(id, "alice")
		n := 0
		for _, m := range msgs {
			if m.Role == "user" && len(m.References) > 0 {
				n++
			}
		}
		return n == 2
	})
	assertPinnedReferences(t, conversation, id, gate, msgs)
}

func assertPinnedReferences(t *testing.T, conversation *Service, id string, gate *gateChat, msgs []conversationschema.ConversationMessage) {
	t.Helper()
	var withRefs conversationschema.ConversationMessage
	for _, m := range msgs {
		if m.Content == "参考 @登录重构 和 @#7" {
			withRefs = m
		}
	}
	got := withRefs.References
	if len(got) != 4 {
		t.Fatalf("deduped references: %+v", got)
	}
	if got[0].Kind != "conversation" || got[0].Anchor != "x2" || got[0].Messages != 2 || got[0].Title != "登录重构" || !strings.HasPrefix(got[0].ID, "ref-") {
		t.Fatalf("conversation pin: %+v", got[0])
	}
	if got[1].Kind != chatref.ReferenceKindGitHubPR || got[1].State != "merged" || got[1].Access != chatref.ReferenceAccessOK || got[1].Title != "Fix login" {
		t.Fatalf("github ok: %+v", got[1])
	}
	if got[2].Access != chatref.ReferenceAccessDenied || got[2].Error == "" {
		t.Fatalf("github denied: %+v", got[2])
	}
	if got[3].Access != chatref.ReferenceAccessUnchecked || got[3].Error != "" {
		t.Fatalf("github unchecked: %+v", got[3])
	}

	gate.mu.Lock()
	prompt, bare := gate.prompts[1], gate.prompts[2]
	gate.mu.Unlock()
	for _, want := range []string{"[Context referenced by the user", "Session \"登录重构\" (2 messages", "保留圆角", "改成直角", `read_reference(ref="` + got[0].ID, "gh pr view 7 -R acme/web", "could not read it", "[/Context referenced by the user]", "参考 @登录重构 和 @#7"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if !strings.Contains(prompt, "gh issue view 1 -R acme/down") {
		t.Fatal("unchecked GitHub reference must still be listed")
	}
	if !strings.Contains(bare, "[/Context referenced by the user]") || strings.Contains(bare, "（见引用）") {
		t.Fatalf("reference-only prompt: %s", bare)
	}

	// An explicitly requested context export includes pinned references.
	preamble, _, _ := conversation.contextPreambleChecked(i18n.EN, id, "none", "", "", false)
	if !strings.Contains(preamble, "Context the user @-referenced earlier") || !strings.Contains(preamble, got[0].ID) || !strings.Contains(preamble, "GitHub acme/web#7") {
		t.Fatalf("preamble: %s", preamble)
	}
}

func TestPinReferencesMarksMissingTargets(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, _, id, _ := referenceFixture(t)
	row, _ := conversation.Require(id, "alice")
	if conversation.References.Pin(row, nil) != nil {
		t.Fatal("no references")
	}
	if err := db.Create(&conversationschema.Conversation{ID: "fresh", UserID: "alice", Title: "新会话"}).Error; err != nil {
		t.Fatal(err)
	}
	out := conversation.References.Pin(row, []chatref.Reference{
		{ID: "ref-a", Kind: "conversation", Target: "gone", Title: "旧标题"},
		{ID: "ref-b", Kind: "conversation", Target: "fresh"},
		{ID: "ref-c", Kind: chatref.ReferenceKindGitHubIssue, Target: "acme/web#3"},
	})
	if len(out) != 3 || out[2].Anchor != "" {
		t.Fatalf("pins: %+v", out)
	}
	withConversation := plugintest.Selected("reference/conversation")
	if withConversation {
		if out[0].Error != chatref.ReferenceErrorDeleted || out[1].Anchor != "" || out[1].Messages != 0 || out[1].Title != "新会话" {
			t.Fatalf("conversation pins: %+v", out)
		}
	} else if out[0].Error != "" || out[1].Title != "" {
		t.Fatalf("unselected conversation source resolved targets: %+v", out)
	}
	block := conversation.References.RenderBlock(i18n.ZH, append(out, chatref.Reference{ID: "ref-d", Kind: "conversation", Target: "x", Title: "坏", Error: "snapshot_unavailable"}))
	for text, want := range map[string]bool{
		"已被删除": withConversation, "还没有消息": withConversation, "暂时无法读取": withConversation,
		"gh issue view 3": plugintest.Selected("reference/github"),
	} {
		if strings.Contains(block, text) != want {
			t.Fatalf("block contains %q, want %t:\n%s", text, want, block)
		}
	}
	if conversation.References.RenderBlock(i18n.ZH, nil) != "" {
		t.Fatal("empty block")
	}
	if _, ok := conversation.References.ReadReferenceInstructions("x", "missing"); ok {
		t.Fatal("missing anchor summary")
	}
}

func TestReferenceBlockStaysWithinBudget(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, _, id, _ := referenceFixture(t)
	row, _ := conversation.Require(id, "alice")
	var refs []chatref.Reference
	for i := range 5 {
		sid := fmt.Sprintf("big%d", i)
		if err := db.Create(&conversationschema.Conversation{ID: sid, UserID: "alice", Title: sid}).Error; err != nil {
			t.Fatal(err)
		}
		seedConversationMessages(t, db, sid, time.Now(), conversationschema.ConversationMessage{ID: sid + "m", Role: "user", Content: strings.Repeat("长", 5000)})
		refs = append(refs, chatref.Reference{ID: "ref-" + sid, Kind: "conversation", Target: sid})
	}
	block := conversation.References.RenderBlock(i18n.ZH, conversation.References.Pin(row, refs))
	if n := len([]rune(block)); n > references.BlockBudget+500 {
		t.Fatalf("block too long: %d", n)
	}
	if !plugintest.Selected("reference/conversation") {
		if strings.Contains(block, "ref-big") || strings.Contains(block, strings.Repeat("长", 10)) || strings.Contains(block, "引用块已达长度上限") {
			t.Fatalf("unselected conversation rendered: %s", block)
		}
		return
	}
	if !strings.Contains(block, `read_reference(ref="ref-big0") 的 messages 分页回查`) || strings.Contains(block, "get_history") || !strings.Contains(block, "引用块已达长度上限") {
		t.Fatalf("truncation markers missing:\n%s", block)
	}
}

func TestSearchReferences(t *testing.T) {
	plugintest.Requires(t, "reference")
	_, db, gh, id, plugins := referenceFixture(t)
	search := plugins.Searcher()
	ctx := context.Background()
	now := time.Now()
	for i := range 22 {
		at := now.Add(-time.Duration(i) * time.Minute)
		if err := db.Create(&conversationschema.Conversation{ID: fmt.Sprintf("s%02d", i), UserID: "alice", Title: fmt.Sprintf("登录 %d", i), Status: sessionstate.Closed, LastActiveAt: &at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&conversationschema.Conversation{ID: "bob1", UserID: "bob", Title: "登录 bob", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: "pct", UserID: "alice", Title: "100% done", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}

	assertSessionConversations(t, search, id)
	if _, err := search.SearchReferences(ctx, id, "bob", chatref.ReferenceSearchQuery{Lane: "conversation"}); err == nil {
		t.Fatal("foreign session searchable")
	}
	if _, err := search.SearchReferences(ctx, id, "alice", chatref.ReferenceSearchQuery{Lane: "jira"}); err == nil {
		t.Fatal("unknown lane")
	}

	res, err := search.SearchReferences(ctx, id, "alice", chatref.ReferenceSearchQuery{Lane: "github", Query: "bug", Kinds: []string{"github_issue"}})
	if !checkReferenceLane(t, "github", res, err) {
		if gh.Count("/search/issues") != 0 {
			t.Fatal("unselected GitHub source made a request")
		}
		return
	}
	items, ok := res.Items.([]hostingapi.GitHubItem)
	if !ok || res.Source != "search" || len(items) != 1 || items[0].Title != "Bug" {
		t.Fatalf("github search: %+v", res)
	}
	if len(gh.Queries) == 0 || !strings.HasPrefix(gh.Queries[len(gh.Queries)-1], "repo:acme/web ") {
		t.Fatalf("scoped to session repo: %v", gh.Queries)
	}
	res, err = search.SearchReferences(ctx, id, "alice", chatref.ReferenceSearchQuery{Lane: "github", Query: "repo:x/y"})
	items, ok = res.Items.([]hostingapi.GitHubItem)
	if err != nil || !ok || res.Error == nil || res.Error.Reason != gitref.GitHubInvalid || string(res.Error.Code) != "github_qualifier_scoped" || res.Error.Params["qualifier"] != "repo" || len(items) != 0 {
		t.Fatalf("lane error: %+v %v", res, err)
	}
	gh.Mu.Lock()
	gh.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	}
	gh.Mu.Unlock()
	res, err = search.SearchReferences(ctx, id, "alice", chatref.ReferenceSearchQuery{Lane: "github", Query: "acme/web#55"})
	if err != nil || res.Error == nil || res.Error.Reason != gitref.GitHubRateLimited || string(res.Error.Code) != "github_rate_limited" ||
		res.Error.ID != "Reference.GitHubRateLimited" || res.Error.Kind != apperr.KindResourceExhausted || res.Error.RetryAfterMs != 3000 {
		t.Fatalf("rate limited: %+v", res.Error)
	}
}

func assertSessionConversations(t *testing.T, search chatref.ReferenceSearcher, id string) {
	t.Helper()
	for _, tc := range []struct {
		q                 string
		page, count, next int
		first             string
	}{
		{"登录", 0, 20, 2, "s00"},
		{"登录", 2, 2, 0, "s20"},
		{"%", 0, 1, 0, "pct"},
		{"", 0, 20, 2, ""},
	} {
		res, err := search.SearchReferences(t.Context(), id, "alice", chatref.ReferenceSearchQuery{Lane: "conversation", Query: tc.q, Page: tc.page})
		if !checkReferenceLane(t, "conversation", res, err) {
			continue
		}
		items, ok := res.Items.([]chatref.ConversationCandidate)
		if !ok || len(items) != tc.count || res.NextPage != tc.next || (tc.first != "" && items[0].Target != tc.first) {
			t.Fatalf("conversation search %+v: %+v", tc, res)
		}
		for _, it := range items {
			if it.Kind != "conversation" || it.Target == id || it.Target == "bob1" {
				t.Fatalf("unexpected candidate %+v", it)
			}
		}
	}
}

func TestConversationReferencesArePinnedOnlyOnExplicitSend(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, _, first, _ := referenceFixture(t)
	gate := newGateChat(false)
	conversation.SetChatterForTest(gate)
	if err := db.Create(&conversationschema.Conversation{ID: "older", UserID: "alice", Title: "登录重构", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	seedConversationMessages(t, db, "older", time.Now().Add(-time.Hour), conversationschema.ConversationMessage{ID: "y1", Role: "user", Content: "要求：保留圆角"})
	source, err := conversation.Require(first, "alice")
	if err != nil {
		t.Fatal(err)
	}
	view, err := conversation.Create(context.Background(), "alice", conversationopsapi.CreateInput{AgentName: "agentA", ProjectID: source.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = conversation.Close(context.Background(), view.ID, "alice") })
	_, err = conversation.SendWithReferences(view.ID, "alice", "x", nil, []chatref.ReferenceInput{{Kind: "conversation", Target: "bobs-or-missing"}})
	withConversation, withGitHub := plugintest.Selected("reference/conversation"), plugintest.Selected("reference/github")
	if withConversation {
		requireReferenceError(t, err, "reference_session_not_found")
	} else {
		requireReferenceError(t, err, "reference_kind_invalid")
	}
	if msgs, err := conversation.Messages(view.ID, "alice"); err != nil || len(msgs) > 0 {
		t.Fatalf("unexpected messages %v: %v", msgs, err)
	}
	var inputs []chatref.ReferenceInput
	if withConversation {
		inputs = append(inputs, chatref.ReferenceInput{Kind: "conversation", Target: "older"})
	}
	if withGitHub {
		inputs = append(inputs, chatref.ReferenceInput{Kind: "github_pr", Target: "acme/web#7"})
	}
	if len(inputs) == 0 {
		return
	}
	if _, err = conversation.SendWithReferences(view.ID, "alice", "", nil, inputs); err != nil {
		t.Fatal(err)
	}
	var msgs []conversationschema.ConversationMessage
	waitFor(t, "first turn", func() bool {
		msgs, _ = conversation.Messages(view.ID, "alice")
		return len(msgs) > 0 && len(msgs[0].References) == len(inputs)
	})
	pinned := msgs[0].References
	if withConversation && (pinned[0].Kind != "conversation" || pinned[0].Anchor != "y1") {
		t.Fatalf("conversation pin: %+v", pinned)
	}
	if last := pinned[len(pinned)-1]; withGitHub && (last.Kind != chatref.ReferenceKindGitHubPR || last.Access != chatref.ReferenceAccessOK) {
		t.Fatalf("GitHub pin: %+v", pinned)
	}
	waitFor(t, "prompt", func() bool {
		gate.mu.Lock()
		defer gate.mu.Unlock()
		return len(gate.prompts) == 1
	})
	gate.mu.Lock()
	defer gate.mu.Unlock()
	prompt := gate.prompts[0]
	if strings.Contains(prompt, "保留圆角") != withConversation || strings.Contains(prompt, "gh pr view 7 -R acme/web") != withGitHub || strings.Contains(prompt, "（见引用）") {
		t.Fatalf("unexpected reference prompt: %s", prompt)
	}
}

func TestSearchLaunchReferences(t *testing.T) {
	plugintest.Requires(t, "reference")
	_, db, gh, id, plugins := referenceFixture(t)
	search := plugins.Searcher()
	ctx := context.Background()
	if err := db.Create(&conversationschema.Conversation{ID: "bob1", UserID: "bob", Title: "bob 的", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	assertLaunchConversations(t, search, nil, id)
	var p repositorytest.Row
	if err := repositorytest.First(db.Where("name = ?", "web"), &p); err != nil {
		t.Fatal(err)
	}
	assertLaunchGitHub(t, search, gh, []string{" " + p.ID, ""})
	if _, err := search.SearchLaunchReferences(ctx, "alice", "agentA", []string{"missing"}, chatref.ReferenceSearchQuery{Lane: "github"}); err == nil {
		t.Fatal("unknown repository accepted")
	}
	if _, err := search.SearchLaunchReferences(ctx, "alice", "", nil, chatref.ReferenceSearchQuery{Lane: "nope"}); err == nil {
		t.Fatal("unknown lane")
	}
}

func assertInvalidReferences(t *testing.T, conversation *Service, id string) {
	for _, tc := range []struct {
		refs []chatref.ReferenceInput
		code apperr.Code
	}{
		{[]chatref.ReferenceInput{{Kind: "conversation", Target: id}}, "self_reference"},
		{[]chatref.ReferenceInput{{Kind: "conversation", Target: "bobs"}}, "reference_session_not_found"},
		{[]chatref.ReferenceInput{{Kind: "conversation", Target: ""}}, "reference_session_not_found"},
		{[]chatref.ReferenceInput{{Kind: "jira", Target: "X-1"}}, "reference_kind_invalid"},
		{[]chatref.ReferenceInput{{Kind: "github_issue", Target: "#3"}}, "reference_github_invalid"},
		{[]chatref.ReferenceInput{{Kind: "github_issue", Target: "a/b#1"}, {Kind: "github_issue", Target: "a/b#2"}, {Kind: "github_issue", Target: "a/b#3"}, {Kind: "github_issue", Target: "a/b#4"}, {Kind: "github_issue", Target: "a/b#5"}, {Kind: "github_issue", Target: "a/b#6"}}, "reference_limit"},
	} {
		_, err := conversation.SendWithReferences(id, "alice", "x", nil, tc.refs)
		var se *ConversationError
		if !errors.As(err, &se) || se.Code != tc.code {
			t.Fatalf("%v: got %v want %s", tc.refs, err, tc.code)
		}
	}
	if _, err := conversation.SendWithReferences(id, "alice", "  ", nil, nil); err == nil {
		t.Fatal("empty message accepted")
	}

}
