package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/artifact/httpapi"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type trackedFile struct {
	*strings.Reader
	closes int
}

func (f *trackedFile) Close() error { f.closes++; return nil }

func (f *trackedFile) OpenFile(context.Context, attachments.FileRef) (attachments.File, error) {
	return attachments.File{
		Artifact: attachments.Artifact{Name: `dir/sub\notes.txt`},
		MimeType: "text/plain", SHA256: "digest", Reader: f,
	}, nil
}

func TestArtifactFileClosesAfterServeContent(t *testing.T) {
	for _, tc := range []struct {
		method, header, value string
		status                int
	}{
		{http.MethodGet, "", "", http.StatusOK},
		{http.MethodHead, "", "", http.StatusOK},
		{http.MethodGet, "Range", "bytes=1-2", http.StatusPartialContent},
		{http.MethodGet, "Range", "bytes=10-", http.StatusRequestedRangeNotSatisfiable},
		{http.MethodGet, "If-None-Match", `"digest"`, http.StatusNotModified},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(tc.method, "/", nil)
		if tc.header != "" {
			c.Request.Header.Set(tc.header, tc.value)
		}
		file := &trackedFile{Reader: strings.NewReader("test")}
		downloads := httpapi.Downloads{Files: file}
		if err := downloads.Download(c, attachments.FileRef{ID: "doc", Revision: 1}); err != nil {
			t.Fatal(err)
		}
		if c.Writer.Status() != tc.status || file.closes != 1 || w.Header().Get("Content-Disposition") != "attachment; filename=notes.txt" {
			t.Fatalf("%s %s %s: status=%d closes=%d headers=%v", tc.method, tc.header, tc.value, c.Writer.Status(), file.closes, w.Header())
		}
	}
}
