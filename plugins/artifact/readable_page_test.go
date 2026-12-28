package artifact_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	"github.com/cocofhu/grasp/plugins/artifact/tools"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// Compare the public HTTP and tool results, including cursors, on the same live grants.
func (s *sharing) page(t *testing.T, search, source, cursor string, limit int) ([]attachments.Info, string) {
	t.Helper()
	query := url.Values{"q": {search}, "source": {source}, "cursor": {cursor}}
	args := map[string]any{"q": search, "source": source, "cursor": cursor}
	if limit > 0 {
		n, _ := json.Marshal(limit)
		query.Set("limit", string(n))
		args["limit"] = json.Number(n)
	}
	var result struct {
		Items      []attachments.Info
		NextCursor string
	}
	for _, tool := range tools.Bind(tools.Inputs{Store: s.service}) {
		if tool.Name != "list_artifacts" {
			continue
		}
		body, failed := tool.Call(t.Context(), toolapi.Invocation{
			SessionID: "B", Arguments: args, HasTool: func(name string) bool { return name == "read_reference" },
		})
		if failed || json.Unmarshal([]byte(body), &result) != nil || result.Items == nil {
			t.Fatalf("MCP list: %s", body)
		}
	}
	engine := gin.New()
	httpapi.RegisterSessionArtifacts(engine.Group("/conversations/:id"), httpapi.Config{
		Artifacts: s.service, Session: func(*gin.Context, string) (conversationapi.SessionRecord, bool) {
			return conversationapi.SessionRecord{}, true
		},
		WriteError: func(_ *gin.Context, err error) { t.Fatal(err) },
	})
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/conversations/B/artifacts?"+query.Encode(), nil))
	var rows []attachments.Artifact
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &rows) != nil || rows == nil || len(rows) != len(result.Items) || rec.Header().Get("X-Next-Cursor") != result.NextCursor {
		t.Fatalf("HTTP %d %s and MCP %+v differ", rec.Code, rec.Body, result)
	}
	for i, a := range rows {
		if a.Info() != result.Items[i] {
			t.Fatalf("HTTP %+v and MCP %+v differ", a, result.Items[i])
		}
	}
	return result.Items, result.NextCursor
}

func TestReadablePageSourcesAndCursor(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	ctx := t.Context()
	own, err := s.service.SaveFile(ctx, "B", "page.html", strings.NewReader("own"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.put(ctx, 3); err != nil {
		t.Fatal(err)
	}
	first := attachments.FileRef{ID: s.ref.ID, Revision: 1}
	for _, ref := range []attachments.FileRef{first, s.ref, s.ref} {
		if err := s.service.SetShare(ctx, "alice", "A", "B", ref, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"z", "a"} {
		s.pin(t, id, messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusUnset, "ctx")
	}
	all, _ := s.page(t, "", "", "", 0)
	if len(all) != 3 {
		t.Fatal(all)
	}
	local, _ := s.page(t, "PaGe.HT", "local", "", 1)
	if len(local) != 1 || local[0].ID != own.ID || !local[0].Local {
		t.Fatal(local)
	}
	pinned, _ := s.page(t, s.ref.ID, "referenced", "", 0)
	if len(pinned) != 1 || !pinned[0].Shared || !pinned[0].Referenced || pinned[0].Ref != "ref-a" || pinned[0].Revision != 2 {
		t.Fatal(pinned)
	}
	if rows, more := s.page(t, "missing", "", "", 1); len(rows) != 0 || more != "" {
		t.Fatal(rows, more)
	}
	var got []attachments.Info
	var cursor string
	for range 3 {
		page, next := s.page(t, "", "", cursor, 1)
		got = append(got, page...)
		cursor = next
	}
	if cursor != "" || !slices.Equal(got, all) {
		t.Fatal(got, cursor)
	}
	rows, next := s.page(t, "page", "shared", "", 1)
	if len(rows) != 1 || rows[0].Revision != 1 || next == "" {
		t.Fatal(rows, next)
	}
	// Delete the boundary grant between reads. An offset would now lose v2.
	if err := s.service.SetShare(ctx, "alice", "A", "B", first, true); err != nil {
		t.Fatal(err)
	}
	if rows, end := s.page(t, "page", "shared", next, 1); end != "" || !slices.Equal(rows, pinned) {
		t.Fatal(rows, end)
	}
	if err := s.service.SetShare(ctx, "alice", "A", "B", s.ref, true); err != nil {
		t.Fatal(err)
	}
	only, _ := s.page(t, "", "referenced", "", 1)
	if len(only) != 1 || only[0].Shared || only[0].Ref != "ref-a" || s.service.CanGetArtifact(ctx, "B", s.ref, false) == nil || s.service.CanGetArtifact(ctx, "B", s.ref, true) != nil {
		t.Fatal(only)
	}
	if err := s.service.SetShare(ctx, "alice", "A", "B", s.ref, false); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Model(&conversationschema.Conversation{}).Where("id = ?", "B").Update("context_id", "new").Error; err != nil {
		t.Fatal(err)
	}
	only, _ = s.page(t, "", "shared", "", 1)
	if len(only) != 1 || only[0].Referenced || only[0].Ref != "" || s.service.CanGetArtifact(ctx, "B", s.ref, false) != nil || s.service.CanGetArtifact(ctx, "B", s.ref, true) == nil {
		t.Fatal(only)
	}
	s.request(t, "GET", "B", 1, "", 404, "")
	s.request(t, "GET", "B", 2, "", 200, "only v2")
	s.request(t, "GET", "B", 3, "", 404, "")
}

func TestLocalReferenceAndInvalidArtifactQueries(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	ctx := t.Context()
	for _, body := range []string{"1", "2", "3"} {
		a, err := s.service.SaveFile(ctx, "B", "page.html", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if a.Revision == 2 {
			s.ref.ID = a.ID
			s.pin(t, "here", messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusUnset, "ctx")
			rows, _ := s.page(t, "", "", "", 1)
			if len(rows) != 1 || !rows[0].Local || !rows[0].Referenced {
				t.Fatal(rows)
			}
		}
	}
	rows, _ := s.page(t, "", "", "", 0)
	if len(rows) != 2 || rows[0].Revision != 2 || rows[0].Ref != "ref-here" || rows[1].Revision != 3 || !rows[1].Local {
		t.Fatal(rows)
	}
	for _, tool := range tools.Bind(tools.Inputs{Store: s.service}) {
		if tool.Name != "list_artifacts" {
			continue
		}
		for _, args := range []map[string]any{{"cursor": "?"}, {"source": "any"}, {"limit": 0}, {"limit": 101}, {"limit": json.Number("1.5")}, {"limit": "1"}, {"q": 0}, {"session_id": "A"}} {
			if body, failed := tool.Call(ctx, toolapi.Invocation{SessionID: "B", Arguments: args}); !failed || strings.Contains(body, "page.html") {
				t.Fatal(args, body)
			}
		}
		body, failed := tool.Call(ctx, toolapi.Invocation{SessionID: "B", Restricted: true})
		if failed || !strings.Contains(body, `"revision":3`) || strings.Contains(body, "ref-here") {
			t.Fatal(body)
		}
	}
}
