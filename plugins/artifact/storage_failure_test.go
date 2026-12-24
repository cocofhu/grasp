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
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	"github.com/cocofhu/grasp/plugins/artifact/tools"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func versionedArtifactDB(t *testing.T) *gorm.DB {
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&conversationschema.Conversation{ID: "chat", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	s := artifact.New(db, 0).Store
	for _, v := range []string{"v1", "v2"} {
		if _, err := s.Save("chat", "doc", "text", v); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestHistoryQueryError(t *testing.T) {
	db := versionedArtifactDB(t)
	service := artifact.New(db, 0)
	doc, _, err := service.Store.GetRecord(t.Context(), "chat", "doc")
	if err != nil {
		t.Fatal(err)
	}
	g := gin.New()
	httpapi.RegisterArtifactCatalog(g.Group("/api"), transport.Config{
		Artifacts: service.API,
		User:      func(*gin.Context) (string, bool) { return "alice", true },
		WriteError: func(c *gin.Context, e error) {
			var failure *apperr.Error
			if !errors.As(e, &failure) || !apperr.IsCode(e, apperr.APIServiceUnavailable) {
				t.Fatalf("unexpected error: %v", e)
			}
			c.AbortWithStatus(failure.Status)
		},
	})
	get := func(suffix string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		g.ServeHTTP(r, httptest.NewRequest("GET", "/api/artifacts/"+doc.ID+suffix, nil))
		return r
	}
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

func TestCanceledArtifactLookup(t *testing.T) {
	svc := artifact.New(versionedArtifactDB(t), 0).API()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, found, err := svc.GetRecord(ctx, "chat", "doc"); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetRecord: %v, %v", found, err)
	}
	if _, found, err := svc.GetByID(ctx, "missing"); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetByID: %v, %v", found, err)
	}
	if _, found, err := svc.GetVersion(ctx, "missing", 1); found || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetVersion: %v, %v", found, err)
	}
	if owned, err := svc.Owned(ctx, "missing", "alice"); owned || !errors.Is(err, context.Canceled) {
		t.Fatalf("Owned: %v, %v", owned, err)
	}
}

type listingHost struct{ store toolregistry.ArtifactStore }

func (h listingHost) ArtifactAccess(string, string) (toolregistry.ArtifactAccess, error) {
	return toolregistry.ArtifactAccess{Store: h.store}, nil
}

func TestMCPListQueryError(t *testing.T) {
	db := versionedArtifactDB(t)
	var list, read toolapi.Handler
	for _, item := range tools.Bind(listingHost{artifact.New(db, 0).API()}) {
		if item.Name == "list_artifacts" {
			list = item.Call
		} else if item.Name == "read_artifact" {
			read = item.Call
		}
	}
	call := func() (string, bool) { return list(t.Context(), toolapi.Invocation{SessionID: "chat"}) }
	if data, bad := call(); bad || !strings.Contains(data, "doc") {
		t.Fatal(data, bad)
	}
	readDoc := func(name string) (string, bool) {
		return read(t.Context(), toolapi.Invocation{SessionID: "chat", Arguments: map[string]any{"name": name}})
	}
	if data, bad := readDoc("doc"); bad || data != "v2" {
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
	if msg, bad := readDoc("doc"); !bad || !strings.Contains(msg, "storage unavailable") || strings.Contains(msg, "fixture:") {
		t.Fatal(msg, bad)
	}
}

func TestFailedNamedDelete(t *testing.T) {
	db := versionedArtifactDB(t)
	service := artifact.New(db, 0)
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
