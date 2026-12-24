package httpapi_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	transport "github.com/cocofhu/grasp/plugins/http/artifacts"
)

func sessionArchive(t *testing.T, service *artifact.Module) func(string) *httptest.ResponseRecorder {
	t.Helper()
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
	return func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/chat/artifacts"+path, nil))
		return rec
	}
}

func TestArchiveUsesDistinctFinalPaths(t *testing.T) {
	service := artifacttest.New(t, databasetest.TemporarySQLite(t), 0)
	names := []string{"one/report.txt", "two/report.txt", "report.txt_1", "other/report.txt", "jan..feb.md", "mar..apr.md", "artifact_1", "artifact"}
	for _, name := range names {
		if _, err := service.Store.Save("chat", name, "text", name); err != nil {
			t.Fatal(err)
		}
	}
	w := sessionArchive(t, service)("/pack")
	if w.Code != http.StatusOK {
		t.Fatalf("archive status = %d", w.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	var contents []string
	for _, file := range z.File {
		if seen[file.Name] || path.Dir(file.Name) != "Demo" {
			t.Errorf("unexpected ZIP member path %q", file.Name)
		}
		seen[file.Name] = true
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents = append(contents, string(body))
	}
	slices.Sort(contents)
	slices.Sort(names)
	if !slices.Equal(contents, names) {
		t.Errorf("archive contents %q, want %q", contents, names)
	}
}

func TestArchiveListFailure(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	service := artifacttest.New(t, db, 0)
	if _, err := service.Store.Save("chat", "hello.txt", "text", "expected"); err != nil {
		t.Fatal(err)
	}
	get := sessionArchive(t, service)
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
