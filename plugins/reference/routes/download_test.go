package routes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

type downloadFixture struct {
	Handlers
	chatref.AttachedReader
	lookupErr error
}

func (h downloadFixture) AttachedFile(context.Context, string, string) (attachments.FileRef, error) {
	return attachments.FileRef{}, h.lookupErr
}

func (downloadFixture) BearerToken(*gin.Context) string { return "token" }

func (downloadFixture) Download(*gin.Context, attachments.FileRef) error {
	panic("invalid reference opened a file")
}

func (downloadFixture) APIErrorWriter() func(*gin.Context, error) {
	return func(c *gin.Context, err error) {
		var failure *apperr.Error
		if !errors.As(err, &failure) {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.String(failure.Status, "%s", failure.Code)
	}
}

func TestDownloadReferenceLookupErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   apperr.Code
	}{
		{attachments.ErrReferenceNotFound, http.StatusNotFound, referencecodes.ReferenceArtifactNotFound},
		{nil, http.StatusUnauthorized, apperr.AuthenticationRequired},
		{fmt.Errorf("wrong context: %w", recordsapi.ErrReferenceTargetNotFound), http.StatusNotFound, referencecodes.ReferenceArtifactNotFound},
		{errors.New("message query unavailable"), http.StatusServiceUnavailable, apperr.APIServiceUnavailable},
	} {
		router := gin.New()
		fixture := downloadFixture{lookupErr: tt.err}
		host := mcp.NewTransport()
		t.Cleanup(host.Stop)
		host.AddScopeSource(func(id string) (string, bool, bool) { return "token", true, id == "dest" })
		if tt.err != nil {
			host.SetActiveSession("dest", &grantsapi.AgentCapabilities{Tools: []string{"read_reference"}})
		}
		router.GET("/mcp/sessions/:sessionId/references/:refId", download(fixture, Inputs{MCP: host, Reader: fixture, Downloads: fixture}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/mcp/sessions/dest/references/r1", nil))
		if !grantsapi.IsGrantable("read_reference") {
			tt.status, tt.code = http.StatusUnauthorized, apperr.AuthenticationRequired
		}
		if w.Code != tt.status || w.Body.String() != string(tt.code) {
			t.Errorf("lookup %v: got %d %s, want %d %s", tt.err, w.Code, w.Body, tt.status, tt.code)
		}
	}
}
