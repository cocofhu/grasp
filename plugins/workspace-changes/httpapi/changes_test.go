package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
)

func TestRefreshReportsLookupFailureWhileSnapshotsStayReadable(t *testing.T) {
	offline := errors.New("resident store offline")
	opts := &changesapi.Access{
		Reader: changestest.NewReader(changestest.ReaderFixture{}),
		Scope:  changesapi.Scope{SpaceID: "shared", Repos: []changesapi.Repo{{Name: "repo"}}},
		Live:   true,
		Workspace: func(context.Context, changesapi.Scope, string) (changesapi.OpenCheckout, error) {
			return nil, offline
		},
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), method, "/", nil)
		Serve(c, opts, func(c *gin.Context, err error) {
			var failure *apperr.Error
			if !errors.As(err, &failure) {
				t.Fatal(err)
			}
			c.AbortWithStatus(failure.Status)
		})
		if method == http.MethodGet {
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"canRefresh":false`) {
				t.Fatalf("read status %d, body %s", w.Code, w.Body.String())
			}
		} else if w.Code != http.StatusServiceUnavailable || len(c.Errors) != 1 || !errors.Is(c.Errors[0].Err, offline) {
			t.Fatalf("refresh status %d, errors %v", w.Code, c.Errors)
		}
	}
}
