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
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
)

type offlineWorkspaces struct{ err error }

func (w offlineWorkspaces) WorkspaceForChanges(context.Context, changesapi.Scope, string) (changesapi.OpenCheckout, error) {
	return nil, w.err
}

func TestRefreshReportsLookupFailureWhileSnapshotsStayReadable(t *testing.T) {
	offline := errors.New("resident store offline")
	cfg := Config{
		User: func(*gin.Context) (string, bool) { return "alice", true },
		SessionRecord: func(id, user string) (conversationapi.SessionRecord, error) {
			return conversationapi.SessionRecord{ID: id, UserID: user, SpaceID: "shared", Repos: []reporef.SessionRepo{{Name: "repo"}}}, nil
		},
		Reader:     changestest.NewReader(changestest.ReaderFixture{}),
		Workspaces: offlineWorkspaces{offline},
		WriteError: func(c *gin.Context, err error) {
			var failure *apperr.Error
			if !errors.As(err, &failure) {
				t.Fatal(err)
			}
			c.AbortWithStatus(failure.Status)
		},
	}
	for method, serve := range map[string]gin.HandlerFunc{http.MethodGet: cfg.List, http.MethodPost: cfg.Refresh} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), method, "/", nil)
		serve(c)
		if method == http.MethodGet {
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"canRefresh":false`) {
				t.Fatalf("read status %d, body %s", w.Code, w.Body.String())
			}
		} else if w.Code != http.StatusServiceUnavailable || len(c.Errors) != 1 || !errors.Is(c.Errors[0].Err, offline) {
			t.Fatalf("refresh status %d, errors %v", w.Code, c.Errors)
		}
	}
}
