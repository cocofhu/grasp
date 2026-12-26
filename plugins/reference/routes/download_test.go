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
	"github.com/cocofhu/grasp/kernel/i18n"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

type downloadFixture struct {
	Handlers
	lookupErr error
}

func (h downloadFixture) LookupAttached(context.Context, i18n.Tag, string, string) (chatref.Attached, error) {
	return chatref.Attached{Reference: chatref.Reference{Kind: chatref.ReferenceKindArtifact, Target: "file", UserID: "u", Anchor: "0"}}, h.lookupErr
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
		{nil, http.StatusNotFound, referencecodes.ReferenceArtifactNotFound},
		{mcp.ErrUnauthorized, http.StatusUnauthorized, apperr.AuthenticationRequired},
		{fmt.Errorf("wrong context: %w", recordsapi.ErrReferenceTargetNotFound), http.StatusNotFound, referencecodes.ReferenceArtifactNotFound},
		{errors.New("message query unavailable"), http.StatusServiceUnavailable, apperr.APIServiceUnavailable},
	} {
		router := gin.New()
		fixture := downloadFixture{lookupErr: tt.err}
		host := mcp.NewTransport()
		t.Cleanup(host.Stop)
		host.AddScopeSource(func(id string) (string, bool, bool) { return "token", true, id == "dest" })
		host.SetReferenceReader(fixture)
		router.GET("/mcp/sessions/:sessionId/references/:refId", download(fixture, Inputs{MCP: host, Downloads: fixture}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/mcp/sessions/dest/references/r1", nil))
		if w.Code != tt.status || w.Body.String() != string(tt.code) {
			t.Errorf("lookup %v: got %d %s, want %d %s", tt.err, w.Code, w.Body, tt.status, tt.code)
		}
	}
}
