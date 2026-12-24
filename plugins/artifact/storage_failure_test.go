package artifact_test

import (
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
	doc, _ := service.Store.GetRecord("chat", "doc")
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
	versions := func() *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		g.ServeHTTP(r, httptest.NewRequest("GET", "/api/artifacts/"+doc.ID+"/versions", nil))
		return r
	}
	if r := versions(); r.Code != 200 || !strings.Contains(r.Body.String(), "revision") {
		t.Fatalf("baseline %d %s", r.Code, r.Body)
	}
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("test:history", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifact_versions" {
			failed = true
			_ = tx.AddError(errors.New("fixture: revisions unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	r := versions()
	if !failed {
		t.Fatal("did not query history")
	}
	if r.Code != http.StatusServiceUnavailable {
		t.Errorf("history query failed but API returned HTTP %d %s", r.Code, r.Body)
	}
}

type listingHost struct{ store toolregistry.ArtifactStore }

func (h listingHost) ArtifactAccess(string, string) (toolregistry.ArtifactAccess, error) {
	return toolregistry.ArtifactAccess{Store: h.store}, nil
}

func TestMCPListQueryError(t *testing.T) {
	db := versionedArtifactDB(t)
	var list toolapi.Handler
	for _, item := range tools.Bind(listingHost{artifact.New(db, 0).API()}) {
		if item.Name == "list_artifacts" {
			list = item.Call
		}
	}
	call := func() (string, bool) { return list(t.Context(), toolapi.Invocation{SessionID: "chat"}) }
	if data, bad := call(); bad || !strings.Contains(data, "doc") {
		t.Fatal(data, bad)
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
}

func TestFailedNamedDelete(t *testing.T) {
	db := versionedArtifactDB(t)
	service := artifact.New(db, 0)
	doc, ok := service.Store.GetRecord("chat", "doc")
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
	if cur, ok := service.Store.GetRecord("chat", "doc"); !ok || cur.Revision != 2 {
		t.Fatal("current version missing")
	}
	if _, ok := service.Store.GetVersion(doc.ID, 1); !ok {
		t.Errorf("delete returned an error and kept v2 but v1 is gone")
	}
}
