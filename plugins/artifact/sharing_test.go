package artifact_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/artifact/tools"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

type shareProject struct {
	artifacttest.Project
	changed bool
}

func (p *shareProject) RequireTool(ctx context.Context, id, token, name string) error {
	if database.InTransaction(ctx) || token != "test-"+id || name != grants.ToolShareArtifact {
		return errors.New("invalid grant")
	}
	return nil
}

func (p *shareProject) CurrentConversationTurn(ctx context.Context, id string) (attachments.Turn, error) {
	turn := attachments.Turn{SessionID: id, TurnID: "turn", ChatID: "chat-" + id}
	if database.InTransaction(ctx) && p.changed {
		turn.TurnID = "next"
	}
	return turn, nil
}

type sharing struct {
	db      *gorm.DB
	service attachments.Service
	project *shareProject
	files   attachments.Delivery
	ref     attachments.FileRef
}

func newSharing(t *testing.T, db *gorm.DB) *sharing {
	t.Helper()
	for _, id := range []string{"A", "B", "C", "user", "project", "deleted", "internal"} {
		row := conversationschema.Conversation{ID: id, ChatID: "chat-" + id, Status: sessionstate.Running, UserID: "alice", ProjectID: "p", SpaceID: "space-" + id, ContextID: "ctx"}
		switch id {
		case "user":
			row.UserID = "bob"
		case "project":
			row.ProjectID = "q"
		case "deleted":
			row.WorkspaceDeleted = true
		case "internal":
			row.UserID = ""
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	p := &shareProject{}
	r := conversation.NewRecords(db)
	m, err := artifact.New(artifact.Inputs{DB: db, ArtifactPins: r, Project: p, ArtifactSessions: r.ArtifactSessions, LockSession: r.LockSession})
	if err != nil {
		t.Fatal(err)
	}
	s := &sharing{db: db, project: p, service: m.API(), files: m.Store.NewDelivery(attachments.DeliveryOptions{CurrentTurn: p.CurrentConversationTurn}, nil)}
	for i := 1; i <= 2; i++ {
		file, err := s.put(t.Context(), i)
		if err != nil || file.Revision != i {
			t.Fatalf("registration %+v: %v", file, err)
		}
		s.ref = attachments.FileRef{ID: file.ArtifactID, Revision: file.Revision}
	}
	return s
}

func (s *sharing) put(ctx context.Context, i int) (attachments.ArtifactAttachment, error) {
	body := fmt.Sprintf("only v%d", i)
	return s.files.Register(ctx, "A", manifest("page.html", body, body))
}

func (s *sharing) assertRead(t *testing.T, id string, rev int, shared, referenced bool) {
	t.Helper()
	rows, err := s.service.List(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		f, err := s.service.OpenSessionFile(t.Context(), id, attachments.FileRef{ID: s.ref.ID, Revision: n})
		if n != rev && id != "A" {
			if !errors.Is(err, attachments.ErrNotFound) {
				t.Fatalf("%s read v%d, err=%v", id, n, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s v%d: %v", id, n, err)
		}
		b, err := io.ReadAll(f.Reader)
		_ = f.Reader.Close()
		if err != nil || string(b) != fmt.Sprintf("only v%d", n) || f.Artifact.Revision != n {
			t.Fatalf("%s v%d: %q %v", id, n, b, err)
		}
	}
	if rev == 0 {
		if len(rows) != 0 {
			t.Fatalf("%s still sees %+v", id, rows)
		}
		return
	}
	if len(rows) != 1 || rows[0].ID != s.ref.ID || rows[0].Revision != rev || rows[0].Shared != shared || rows[0].Referenced != referenced {
		t.Fatalf("%s list %+v", id, rows)
	}
}

func (s *sharing) pin(t *testing.T, id string, role messageapi.ConversationMessageRole, status messageapi.ConversationMessageStatus, contextID string) {
	t.Helper()
	pin := chatref.Reference{ID: "ref-" + id, Kind: chatref.ReferenceKindArtifact, Target: s.ref.ID, Anchor: "2"}
	row := conversationschema.ConversationMessage{ID: id, SessionID: "B", ContextID: contextID, Role: role, Status: status, References: []chatref.Reference{pin}}
	if err := s.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func TestArtifactSharing(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		s := newSharing(t, db)
		ctx := t.Context()
		s.request(t, "PUT", "A", 2, "/B", 204, "")
		if _, err := s.put(ctx, 3); err != nil {
			t.Fatal(err)
		}
		if err := s.service.SetShare(ctx, "alice", "A", "B", s.ref, false); err != nil {
			t.Fatal(err)
		}
		s.assertRead(t, "A", 3, false, false)
		s.assertRead(t, "B", 2, true, false)
		s.assertRead(t, "C", 0, false, false)
		s.checkScope(t)
		s.checkHTTP(t)
		s.pin(t, "queued", messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusQueued, "ctx")
		s.pin(t, "assistant", messageapi.ConversationMessageRoleAssistant, messageapi.ConversationMessageStatusUnset, "ctx")
		s.pin(t, "old", messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusUnset, "earlier")
		s.assertRead(t, "B", 0, false, false)
		s.pin(t, "user", messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusUnset, "ctx")
		s.assertRead(t, "B", 2, false, true)
		s.request(t, "PUT", "A", 2, "/B", 204, "")
		s.assertRead(t, "B", 2, true, true)
		s.request(t, "DELETE", "A", 2, "/B", 204, "")
		s.assertRead(t, "B", 2, false, true)
		s.request(t, "GET", "B", 2, "", 200, "only v2")
		if err := s.service.SetShare(ctx, "alice", "A", "C", s.ref, false); err != nil {
			t.Fatal(err)
		}
		if err := s.service.DeleteByID(ctx, s.ref.ID); err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := db.Model(&artifactschema.ArtifactShare{}).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("orphan shares: %d %v", n, err)
		}
		s.assertRead(t, "B", 0, false, false)
		t.Log("A v3, B v2 only, C denied; duplicate grants, withdrawal, independent explicit pin, deletion verified")
	})
}

func (s *sharing) checkScope(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	for _, target := range []string{"A", "user", "project", "deleted", "internal", "missing", ""} {
		if s.service.SetShare(ctx, "alice", "A", target, s.ref, false) == nil {
			t.Errorf("allowed %q", target)
		}
	}
	if s.service.SetShare(ctx, "bob", "A", "B", s.ref, true) == nil ||
		s.service.SetShare(ctx, "alice", "B", "C", s.ref, false) == nil ||
		s.service.SetShare(tenant.Bind(ctx, tenant.Principal{TenantID: "other", Subject: "alice"}), "alice", "A", "C", s.ref, false) == nil {
		t.Fatal("accepted invalid scope or onward share")
	}
	for _, n := range []int{-1, 0, 4} {
		ref := attachments.FileRef{ID: s.ref.ID, Revision: n}
		if s.service.SetShare(ctx, "alice", "A", "B", ref, false) == nil {
			t.Fatalf("granted v%d", n)
		}
		if _, err := s.service.OpenSessionFile(ctx, "B", ref); err == nil {
			t.Fatalf("opened v%d", n)
		}
	}
	var count int64
	if err := s.db.Model(&conversationschema.ConversationMessage{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("sent messages: %d %v", count, err)
	}
}

func (s *sharing) request(t *testing.T, method, id string, rev int, suffix string, want int, text string) {
	t.Helper()
	s.requestAs(t, "alice", method, id, rev, suffix, want, text)
}

func (s *sharing) requestAs(t *testing.T, user, method, id string, rev int, suffix string, want int, text string) {
	t.Helper()
	router := gin.New()
	cfg := httpapi.Config{
		Artifacts: s.service, User: func(*gin.Context) (string, bool) { return user, true },
		Session: func(*gin.Context, string) (conversationapi.SessionRecord, bool) {
			return conversationapi.SessionRecord{}, true
		},
		WriteError: func(c *gin.Context, err error) {
			var public *apperr.Error
			if !errors.As(err, &public) {
				t.Fatal(err)
			}
			c.AbortWithStatus(public.Status)
		},
	}
	httpapi.RegisterSessionArtifacts(router.Group("/conversations/:id"), cfg)
	path := "/conversations/" + id + "/artifacts"
	if rev != 0 {
		path += fmt.Sprintf("/%s/versions/%d", s.ref.ID, rev)
		switch suffix {
		case "":
			path += "/download?revision=3"
		case "/shares":
			path += suffix
		default:
			path += "/shares" + suffix
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	if rec.Code != want || !strings.Contains(rec.Body.String(), text) {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	if rev == 0 && want == 200 {
		var rows []attachments.Artifact
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil || len(rows) > 1 {
			t.Fatalf("session list %s: %v", rec.Body.String(), err)
		}
	}
}

func (s *sharing) checkHTTP(t *testing.T) {
	t.Helper()
	s.request(t, "GET", "B", 0, "", 200, `"revision":2`)
	s.request(t, "GET", "B", 2, "", 200, "only v2")
	s.request(t, "GET", "B", 3, "", 404, "")
	s.request(t, "GET", "C", 2, "", 404, "")
	s.request(t, "PUT", "B", 2, "/C", 404, "")
	s.request(t, "PUT", "A", 2, "/project", 404, "")
	s.request(t, "PUT", "A", 2, "/user", 404, "")
	s.request(t, "PUT", "A", 2, "/B", 204, "")
	targets, err := s.service.ShareTargets(t.Context(), "alice", "A", s.ref)
	if err != nil || len(targets) != 1 || targets[0] != "B" {
		t.Fatalf("targets=%v %v", targets, err)
	}
	for range 2 {
		s.request(t, "DELETE", "A", 2, "/B", 204, "")
	}
	s.request(t, "GET", "B", 0, "", 200, "[]")
	s.request(t, "GET", "B", 2, "", 404, "")
}

func TestArtifactSharePageWithoutAssistantPermissions(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	records := conversation.NewRecords(s.db)
	module, err := artifact.New(artifact.Inputs{
		DB: s.db, ArtifactPins: records, ArtifactSessions: records.ArtifactSessions, LockSession: records.LockSession,
	})
	if err != nil {
		t.Fatal(err)
	}
	// No assistant permission provider or turn is installed. Only the page
	// user can manage grants, even if the route has already loaded a session.
	s.service = module.API()
	if err := s.service.ShareArtifact(t.Context(), "A", "test-A", "B", s.ref, false); !errors.Is(err, attachments.ErrNotFound) {
		t.Fatalf("accepted a grant without a permission provider: %v", err)
	}
	s.requestAs(t, "bob", "PUT", "A", 2, "/B", 404, "")
	s.request(t, "GET", "A", 2, "/shares", 200, "[]")
	s.request(t, "GET", "B", 2, "", 404, "")
	s.request(t, "PUT", "A", 2, "/B", 204, "")
	s.requestAs(t, "bob", "GET", "A", 2, "/shares", 404, "")
	s.requestAs(t, "bob", "DELETE", "A", 2, "/B", 404, "")
	s.request(t, "GET", "A", 2, "/shares", 200, `["B"]`)
	s.request(t, "GET", "B", 2, "", 200, "only v2")
	s.request(t, "DELETE", "A", 2, "/B", 204, "")
	s.request(t, "GET", "A", 2, "/shares", 200, "[]")
	s.request(t, "GET", "B", 2, "", 404, "")
}

func TestArtifactShareConcurrentOverwrite(t *testing.T) {
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	s := newSharing(t, db)
	ctx := t.Context()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 12 {
		wg.Go(func() {
			<-start
			if i == 0 {
				if _, err := s.put(ctx, 3); err != nil {
					t.Error(err)
				}
				return
			}
			if err := s.service.SetShare(ctx, "alice", "A", "B", s.ref, false); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	s.assertRead(t, "A", 3, false, false)
	s.assertRead(t, "B", 2, true, false)
}

func assertSharedStream(t *testing.T, get toolapi.Handler, inv toolapi.Invocation, result string, denied bool) {
	t.Helper()
	var data strings.Builder
	inv.Download = func(reader io.Reader, n int64) error {
		if denied {
			t.Fatal("denied stream opened")
		}
		copied, err := io.Copy(&data, reader)
		if copied != n {
			t.Fatalf("size %d != %d", copied, n)
		}
		return err
	}
	if meta, failed := get(t.Context(), inv); failed != denied || meta != result {
		t.Fatalf("stream and metadata disagree: %s", meta)
	}
	if !denied && data.String() != "only v2" {
		t.Fatalf("wrong shared bytes %q", data.String())
	}
}

func assertSharedManifest(t *testing.T, id, body string) {
	t.Helper()
	var meta struct {
		ArtifactID, Name, SHA256 string
		Revision, SizeBytes      int
	}
	if json.Unmarshal([]byte(body), &meta) != nil ||
		meta.ArtifactID != id || meta.Revision != 2 || meta.Name != "page.html" ||
		meta.SizeBytes != len("only v2") || meta.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("only v2"))) {
		t.Fatalf("B: %q", body)
	}
}

func TestArtifactShareTools(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	handlers := map[string]toolapi.Handler{}
	for _, tool := range tools.Bind(tools.Inputs{Store: s.service, Files: s.files}) {
		handlers[string(tool.Name)] = tool.Call
	}
	call := func(tool, session string, args map[string]any, fail bool) string {
		t.Helper()
		inv := toolapi.Invocation{SessionID: session, Token: "test-" + session, Arguments: args}
		result, failed := handlers[tool](t.Context(), inv)
		if tool == "get_artifact" {
			assertSharedStream(t, handlers[tool], inv, result, fail)
		}
		if failed != fail {
			t.Fatalf("%s as %s: %s", tool, session, result)
		}
		return result
	}
	access := map[string]any{"artifact_id": s.ref.ID, "revision": json.Number("2")}
	if _, ok := handlers["share_artifact"]; ok {
		t.Fatal("removed agent sharing tool is still bound")
	}
	if _, err := s.put(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	call("get_artifact", "B", access, true)
	if err := s.service.SetShare(t.Context(), "alice", "A", "B", s.ref, false); err != nil {
		t.Fatal(err)
	}
	assertSharedManifest(t, s.ref.ID, call("get_artifact", "B", access, false))
	restricted := toolapi.Invocation{SessionID: "B", Token: "test-B", Restricted: true, Arguments: access}
	if _, failed := handlers["get_artifact"](t.Context(), restricted); !failed {
		t.Fatal("restricted scope read a share")
	}
	restricted.Arguments = nil
	if body, failed := handlers["list_artifacts"](t.Context(), restricted); failed || body != `{"items":[]}` {
		t.Fatalf("restricted listing: %q", body)
	}
	call("get_artifact", "B", map[string]any{"name": "page.html"}, true)
	call("get_artifact", "B", map[string]any{"artifact_id": s.ref.ID, "revision": 3}, true)
	call("get_artifact", "C", access, true)
	if err := s.service.SetShare(t.Context(), "alice", "B", "C", s.ref, false); err == nil {
		t.Fatal("forwarded a received grant")
	}
	call("pin_artifact", "B", access, true)
	forward := map[string]any{"artifact_id": s.ref.ID, "revision": 2, "operation_id": "forward"}
	if result := call("send_artifact", "B", forward, true); !strings.Contains(result, "not readable in current scope") {
		t.Fatalf("expected scope denial: %s", result)
	}
	if body := call("list_artifacts", "B", nil, false); !strings.Contains(body, `"revision":2`) {
		t.Fatal(body)
	}
	if err := s.service.SetShare(t.Context(), "alice", "A", "B", s.ref, true); err != nil {
		t.Fatal(err)
	}
	call("get_artifact", "B", access, true)
	if body := call("list_artifacts", "B", nil, false); body != `{"items":[]}` {
		t.Fatal(body)
	}
}

// Go callers may still implement the former turn-based permission contract.
// This adapter is deliberately absent from the MCP store and tool registry.
func TestArtifactShareLegacyAdapter(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	ctx := t.Context()
	for _, target := range []string{"A", "user", "project", "deleted", "internal", "missing", ""} {
		if err := s.service.ShareArtifact(ctx, "A", "test-A", target, s.ref, false); err == nil {
			t.Errorf("allowed %q", target)
		}
	}
	if err := s.service.ShareArtifact(ctx, "A", "test-A", "B", s.ref, false); err != nil {
		t.Fatal(err)
	}
	s.assertRead(t, "B", 2, true, false)
	if s.service.ShareArtifact(ctx, "B", "test-B", "C", s.ref, false) == nil ||
		s.service.ShareArtifact(ctx, "A", "invalid", "C", s.ref, false) == nil {
		t.Fatal("accepted onward share or invalid grant")
	}
	s.project.changed = true
	if s.service.ShareArtifact(ctx, "A", "test-A", "C", s.ref, false) == nil {
		t.Fatal("stale turn")
	}
	s.project.changed = false
	if err := s.service.ShareArtifact(ctx, "A", "test-A", "B", s.ref, true); err != nil {
		t.Fatal(err)
	}
	s.assertRead(t, "B", 0, false, false)

	// Overwrite the live version before changing the archived creator.
	if _, err := s.put(ctx, 3); err != nil {
		t.Fatal(err)
	}
	write := s.db.Model(&artifactschema.ArtifactVersion{}).
		Where("artifact_id = ? AND revision = ?", s.ref.ID, s.ref.Revision).
		Update("creator_chat_id", "another-chat")
	if write.Error != nil || write.RowsAffected != 1 {
		t.Fatalf("expected one archived version, got %d: %v", write.RowsAffected, write.Error)
	}
	if err := s.service.ShareArtifact(ctx, "A", "test-A", "B", s.ref, false); !errors.Is(err, attachments.ErrNotFound) {
		t.Fatalf("foreign incarnation: %v", err)
	}
}

func TestArtifactShareVersionAndRecipientScope(t *testing.T) {
	s := newSharing(t, databasetest.TemporarySQLite(t))
	ctx := t.Context()
	if _, err := s.put(ctx, 3); err != nil {
		t.Fatal(err)
	}
	first := attachments.FileRef{ID: s.ref.ID, Revision: 1}
	for _, ref := range []attachments.FileRef{first, s.ref} {
		if err := s.service.SetShare(ctx, "alice", "A", "B", ref, false); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.service.ReadableArtifacts(ctx, "B")
	if err != nil || len(rows) != 2 || rows[0].Revision != 1 || rows[1].Revision != 2 {
		t.Fatalf("independent revisions: %+v %v", rows, err)
	}
	if err := s.service.SetShare(ctx, "alice", "A", "B", first, true); err != nil {
		t.Fatal(err)
	}
	s.assertRead(t, "B", 2, true, false)
	s.pin(t, "pinned", messageapi.ConversationMessageRoleUser, messageapi.ConversationMessageStatusUnset, "ctx")
	s.assertRead(t, "B", 2, true, true)

	update := func(field string, value any) {
		t.Helper()
		if err := s.db.Model(&conversationschema.Conversation{}).Where("id = ?", "B").Update(field, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	update("context_id", "")
	s.assertRead(t, "B", 2, true, false)
	update("context_id", "ctx")
	for _, change := range []struct {
		field     string
		out, back any
	}{
		{"project_id", "other", "p"},
		{"user_id", "bob", "alice"},
		{"workspace_deleted", true, false},
	} {
		update(change.field, change.out)
		s.assertRead(t, "B", 0, false, false)
		s.request(t, "GET", "B", 2, "", 404, "")
		if targets, err := s.service.ShareTargets(ctx, "alice", "A", s.ref); err != nil || len(targets) != 0 {
			t.Fatalf("stale grant visible for changed %s: %v %v", change.field, targets, err)
		}
		update(change.field, change.back)
	}
}

func TestSideChatArtifactCollection(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		s := newSharing(t, db)
		ctx := t.Context()
		for _, id := range []string{"A-side", "A-sibling", "B-side"} {
			main := id[:1]
			row := conversationschema.Conversation{ID: id, ChatID: "chat-" + id, Status: sessionstate.Running, UserID: "alice", ProjectID: "p", SpaceID: "space-" + main, SourceSessionID: main, ContextID: "ctx"}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
		// Two chats can publish the same name without overwriting each other.
		child, err := s.service.SaveFile(ctx, "A-side", "page.html", strings.NewReader("side version"))
		if err != nil || child.ID == s.ref.ID {
			t.Fatalf("separate versions: %+v %v", child, err)
		}
		ref := attachments.FileRef{ID: child.ID, Revision: child.Revision}
		s.checkGroupAccess(t, ref)
		s.checkGroupShare(t)
		if _, err := s.put(ctx, 3); err != nil {
			t.Fatal(err)
		}
		s.assertRead(t, "B-side", 2, true, false)
		if err := s.service.SetShare(ctx, "alice", "A", "B", s.ref, true); err != nil {
			t.Fatal(err)
		}
		s.assertRead(t, "B-side", 0, false, false)
	})
}

func (s *sharing) checkGroupAccess(t *testing.T, ref attachments.FileRef) {
	t.Helper()
	ctx := t.Context()
	for _, id := range []string{"A", "A-side", "A-sibling"} {
		items, err := s.service.List(ctx, id)
		if err != nil || len(items) != 2 || !items[0].Local || !items[1].Local {
			t.Fatalf("group of %s: %v %v", id, items, err)
		}
		for _, version := range []attachments.FileRef{ref, s.ref, {ID: s.ref.ID, Revision: 1}} {
			if err := s.service.CanGetArtifact(ctx, id, version, false); err != nil {
				t.Fatalf("group read %s: %v", id, err)
			}
		}
	}
	for _, id := range []string{"B", "B-side", "user", "project", "deleted"} {
		if err := s.service.CanGetArtifact(ctx, id, ref, false); !errors.Is(err, attachments.ErrNotFound) {
			t.Fatalf("outside read %s: %v", id, err)
		}
	}
}

func (s *sharing) checkGroupShare(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	if err := s.service.SetShare(ctx, "alice", "A", "A-side", s.ref, false); !errors.Is(err, attachments.ErrNotFound) {
		t.Fatalf("redundant share: %v", err)
	}
	for _, id := range []string{"B-side", "B"} {
		if err := s.service.SetShare(ctx, "alice", "A", id, s.ref, false); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := s.service.ShareTargets(ctx, "alice", "A", s.ref)
	if err != nil || len(ids) != 1 || ids[0] != "B" {
		t.Fatalf("unexpected share targets: %v, %v", ids, err)
	}
}
