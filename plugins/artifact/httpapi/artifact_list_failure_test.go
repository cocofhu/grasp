package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
)

func TestArchiveListFailure(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	service := artifact.New(db, 0)
	if _, err := service.Store.Save("chat", "hello.txt", "text", "expected"); err != nil {
		t.Fatal(err)
	}
	g := gin.New()
	httpapi.RegisterSessionArtifacts(g.Group("/sessions/:id"), transport.Config{
		Artifacts:  service.API,
		Session:    func(*gin.Context, string) (string, time.Time, bool) { return "Demo", time.Time{}, true },
		Attachment: func(s string) string { return s },
		WriteError: func(c *gin.Context, err error) {
			var failure *apperr.Error
			if !errors.As(err, &failure) {
				t.Fatal(err)
			}
			c.AbortWithStatus(failure.Status)
		},
	})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/chat/artifacts"+path, nil))
		return rec
	}
	baseline := get("/pack")
	if baseline.Code != 200 || baseline.Body.Len() <= 22 {
		t.Fatal("bad fixture")
	}
	failed := false
	if err := db.Callback().Query().Before("gorm:query").Register("test:failedquery", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			failed = true
			_ = tx.AddError(errors.New("fixture: database unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	rec := get("/pack")
	if !failed {
		t.Fatal("injected error did not run")
	}
	if rec.Code != http.StatusServiceUnavailable || rec.Body.Len() != 0 {
		t.Errorf("failed list returned HTTP %d with %d byte response (healthy archive has %d bytes)", rec.Code, rec.Body.Len(), baseline.Body.Len())
	}
	if list := get(""); list.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed list returned HTTP %d", list.Code)
	}
}
