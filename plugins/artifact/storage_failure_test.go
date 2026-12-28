package artifact_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	"github.com/cocofhu/grasp/plugins/artifact/tools"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func versionedArtifactDB(t *testing.T) *gorm.DB {
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&conversationschema.Conversation{ID: "chat", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	s := artifacttest.New(t, db, 0).Store
	for _, v := range []string{"v1", "v2"} {
		if _, err := s.Save("chat", "doc", "text", v); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func historyRequest(t *testing.T, db *gorm.DB, id string) func(string) *httptest.ResponseRecorder {
	t.Helper()
	service := artifacttest.New(t, db, 0)
	g := gin.New()
	httpapi.RegisterArtifactCatalog(g.Group("/api"), httpapi.Config{
		Artifacts: service.API(),
		User:      func(*gin.Context) (string, bool) { return "alice", true },
		WriteError: func(c *gin.Context, e error) {
			var failure *apperr.Error
			if !errors.As(e, &failure) || (failure.Status == http.StatusServiceUnavailable && !apperr.IsCode(e, apperr.APIServiceUnavailable)) {
				t.Fatalf("unexpected error: %v", e)
			}
			c.AbortWithStatus(failure.Status)
		},
	})
	return func(suffix string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		g.ServeHTTP(r, httptest.NewRequest("GET", "/api/artifacts/"+id+suffix, nil))
		return r
	}
}

func TestHistoryQueryError(t *testing.T) {
	db := versionedArtifactDB(t)
	doc, _, err := artifacttest.New(t, db, 0).Store.GetRecord(t.Context(), "chat", "doc")
	if err != nil {
		t.Fatal(err)
	}
	get := historyRequest(t, db, doc.ID)
	if r := get("/versions"); r.Code != 200 || !strings.Contains(r.Body.String(), "revision") {
		t.Fatalf("baseline %d %s", r.Code, r.Body)
	}
	target := "artifact_versions"
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("test:history", func(tx *gorm.DB) {
		if tx.Statement.Table == target {
			failed = true
			_ = tx.AddError(errors.New("fixture: storage unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"artifact_versions", "artifacts"} {
		target = table
		for _, path := range []string{"/versions", "/versions/1/content"} {
			failed = false
			r := get(path)
			if !failed || r.Code != http.StatusServiceUnavailable {
				t.Errorf("GET %s failing %s: fault injected=%v status=%d", path, table, failed, r.Code)
			}
		}
	}
}

func missingLiveFile(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	db := versionedArtifactDB(t)
	var id string
	if err := db.Table("artifacts").Select("id").Where("session_id = ?", "chat").Row().Scan(&id); err != nil {
		t.Fatal(err)
	}
	ref := filestore.Prefix + filestore.Text + "/" + strings.Repeat("0", 64)
	if err := db.Exec("UPDATE artifacts SET content = ? WHERE id = ?", ref, id).Error; err != nil {
		t.Fatal(err)
	}
	return db, id
}

func TestArchivedVersionSurvivesMissingLiveFile(t *testing.T) {
	db, id := missingLiveFile(t)
	get := historyRequest(t, db, id)
	for _, test := range []struct {
		path   string
		status int
		body   string
	}{
		{"/content", http.StatusServiceUnavailable, ""},
		{"/versions", http.StatusOK, `"revision":1`},
		{"/versions/1/content", http.StatusOK, `"content":"v1"`},
		{"/raw?revision=1", http.StatusOK, "v1"},
		{"/versions/9/content", http.StatusNotFound, ""},
		{"/versions/0/content", http.StatusBadRequest, ""},
	} {
		if r := get(test.path); r.Code != test.status || !strings.Contains(r.Body.String(), test.body) {
			t.Errorf("GET %s: %d %s", test.path, r.Code, r.Body)
		}
	}
	if err := artifacttest.New(t, db, 0).API().DeleteByID(t.Context(), id); err != nil {
		t.Fatalf("delete without live payload: %v", err)
	}
	if r := get("/versions"); r.Code != http.StatusNotFound {
		t.Errorf("history after removal: %d", r.Code)
	}
}

type archivedReply struct{ files []attachments.Attachment }

func (*archivedReply) LockReply(context.Context, attachments.DeliveryTarget) error { return nil }

func (r *archivedReply) AppendDeliveryToReply(_ context.Context, _, _, _ string, file attachments.Attachment) error {
	r.files = append(r.files, file)
	return nil
}

func TestPinArchivedVersionSurvivesMissingLiveFile(t *testing.T) {
	db, id := missingLiveFile(t)
	ctx := t.Context()
	const token = "active-token"
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "chat").
		Updates(conversationschema.Conversation{Status: sessionstate.Running, ChatID: "worker"}).Error; err != nil {
		t.Fatal(err)
	}
	service := artifacttest.New(t, db, 0).API()
	pinned := attachments.FileRef{ID: id, Revision: 1}
	if err := service.PinArtifact(ctx, "chat", token, pinned); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []attachments.FileRef{{ID: id}, {ID: id, Revision: 2}, {ID: id, Revision: 3}} {
		if err := service.PinArtifact(ctx, "chat", token, ref); err == nil {
			t.Errorf("pinned an unavailable file: %+v", ref)
		}
	}
	sessions := conversation.NewRecords(db)
	binding, err := sessions.ChatBinding(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", "chat").Update("chat_id", "replacement-worker").Error; err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaveArtifactPin(ctx, binding, attachments.FileRef{ID: "other"}); err == nil {
		t.Fatal("a stale binding changed the pin")
	}
	row, err := sessions.Load("chat")
	if err != nil || row.PreviewArtifact == nil || *row.PreviewArtifact != pinned {
		t.Fatalf("expected original pin, got %+v (%v)", row, err)
	}
}

func TestSendArchivedVersionSurvivesMissingLiveFile(t *testing.T) {
	db, id := missingLiveFile(t)
	reply := &archivedReply{}
	module := artifacttest.New(t, db, 0)
	files := module.Store.NewDelivery(attachments.DeliveryOptions{
		Replies: reply,
		CurrentTurn: func(context.Context, string) (attachments.Turn, error) {
			return attachments.Turn{SessionID: "chat", TurnID: "turn"}, nil
		},
	}, delivery.Commit)
	var send toolapi.Handler
	for _, item := range tools.Bind(tools.Inputs{Store: module.API(), Files: files}) {
		if item.Name == "send_artifact" {
			send = item.Call
		}
	}
	if send == nil {
		t.Fatal("send_artifact missing")
	}
	invoke := func(sessionID string, revision int) (string, bool) {
		return send(t.Context(), toolapi.Invocation{SessionID: sessionID, Arguments: map[string]any{"artifact_id": id, "revision": revision, "operation_id": "archive"}})
	}
	if msg, bad := invoke("other", 1); !bad || !strings.Contains(msg, "scope") {
		t.Errorf("wrong session: %q", msg)
	}
	if msg, bad := invoke("chat", 2); !bad || !strings.HasPrefix(msg, "send_artifact failed: ") || len(reply.files) != 0 {
		t.Errorf("missing live file: %q, reply %+v", msg, reply.files)
	}
	for revision, code := range map[int]apperr.Code{2: artifactcodes.ArtifactFileUnavailable, 3: artifactcodes.ArtifactRecordNotFound} {
		_, err := module.API().OpenFile(t.Context(), attachments.FileRef{ID: id, Revision: revision})
		if !apperr.IsCode(err, code) {
			t.Errorf("open revision %d: got %v, want %s", revision, err, code)
		}
	}
	if msg, bad := invoke("chat", 1); bad || len(reply.files) != 1 || reply.files[0].ArtifactID != id || reply.files[0].Revision != 1 {
		t.Errorf("send v1: %q, reply %+v", msg, reply.files)
	}
}

func TestCanceledArtifactLookup(t *testing.T) {
	svc := artifacttest.New(t, versionedArtifactDB(t), 0).API()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, found, err := svc.GetRecord(ctx, "chat", "doc"); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetRecord: %v, %v", found, err)
	}
	if _, found, err := svc.GetByID(ctx, "missing"); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetByID: %v, %v", found, err)
	}
	if _, found, err := svc.ArtifactSession(ctx, "missing"); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("ArtifactSession: %v, %v", found, err)
	}
	if _, found, err := svc.GetVersion(ctx, "missing", 1); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetVersion: %v, %v", found, err)
	}
	if owned, err := svc.Owned(ctx, "missing", "alice"); owned || !errors.Is(err, context.Canceled) {
		t.Fatalf("Owned: %v, %v", owned, err)
	}
}

func TestMCPListQueryError(t *testing.T) {
	db := versionedArtifactDB(t)
	var list, read toolapi.Handler
	for _, item := range tools.Bind(tools.Inputs{Store: artifacttest.New(t, db, 0).API()}) {
		if item.Name == "list_artifacts" {
			list = item.Call
		} else if item.Name == "get_artifact" {
			read = item.Call
		}
	}
	call := func() (string, bool) { return list(t.Context(), toolapi.Invocation{SessionID: "chat"}) }
	if data, bad := call(); bad || !strings.Contains(data, "doc") {
		t.Fatal(data, bad)
	}
	doc, _, err := artifacttest.New(t, db, 0).Store.GetRecord(t.Context(), "chat", "doc")
	if err != nil {
		t.Fatal(err)
	}
	readDoc := func(id string) (string, bool) {
		return read(t.Context(), toolapi.Invocation{SessionID: "chat", Arguments: map[string]any{"artifact_id": id, "revision": 2}})
	}
	if data, bad := readDoc(doc.ID); bad || !strings.Contains(data, "fb04dcb6970e4c3d1873de51fd5a50d7bb46b3383113602665c350ec40b5f990") {
		t.Fatal(data, bad)
	}
	if msg, bad := readDoc("absent"); !bad || !strings.Contains(msg, "not found") {
		t.Fatal(msg, bad)
	}
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("test:artifacts", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			failed = true
			_ = tx.AddError(errors.New("fixture: list unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	a, bad := call()
	if !failed {
		t.Fatal("did not query artifacts")
	}
	if !bad || strings.Contains(a, "fixture:") {
		t.Errorf("MCP list query failed but returned success: %s", a)
	}
	if msg, bad := readDoc(doc.ID); !bad || !strings.Contains(msg, "storage unavailable") || strings.Contains(msg, "fixture:") {
		t.Fatal(msg, bad)
	}
}

func TestFailedNamedDelete(t *testing.T) {
	db := versionedArtifactDB(t)
	service := artifacttest.New(t, db, 0)
	doc, ok, err := service.Store.GetRecord(t.Context(), "chat", "doc")
	if err != nil {
		t.Fatal(err)
	}
	versions, listErr := service.Store.ListVersions(t.Context(), doc.ID)
	if !ok || listErr != nil || len(versions) != 1 {
		t.Fatal("invalid fixture")
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:delete", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			_ = tx.AddError(errors.New("fixture: cannot delete current version"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.API().Delete(t.Context(), "chat", "doc"); err == nil {
		t.Fatal("injected delete did not fail")
	}
	if cur, ok, err := service.Store.GetRecord(t.Context(), "chat", "doc"); err != nil || !ok || cur.Revision != 2 {
		t.Fatal("current version missing")
	}
	if _, ok, err := service.Store.GetVersion(t.Context(), doc.ID, 1); err != nil || !ok {
		t.Errorf("delete returned an error and kept v2 but v1 is gone")
	}
}
