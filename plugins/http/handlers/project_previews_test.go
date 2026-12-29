package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/preview"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

type previewProjects struct{ ProjectRoutes }

func (previewProjects) ExecutionOwner(_ context.Context, actor, project string) (string, error) {
	if project == "shop" {
		return actor, nil
	}
	return "", context.Canceled
}

func (previewProjects) List(context.Context, string) ([]projectapi.Project, error) {
	return []projectapi.Project{{ID: "shop"}}, nil
}

func TestPreviewPolicyInvalidRequest(t *testing.T) {
	s := preview.New(databasetest.TemporarySQLite(t), nil, preview.Options{})
	h := Handlers{Projects: previewProjects{}, Preview: s}
	for _, tc := range []struct {
		body string
		code int
	}{
		{"{", 400}, {"{}", 400}, {`{"enabled":null}`, 400}, {`{"enabled":"yes"}`, 400}, {`{"enabled":false}`, 200},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "projectId", Value: "shop"}}
		c.Request = httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(tc.body))
		h.previewPolicy(c)
		if w.Code != tc.code {
			t.Fatal(tc.body, w.Code, w.Body)
		}
	}
	if enabled, err := s.AutoShots(t.Context(), "shop"); err != nil || enabled {
		t.Fatal(enabled, err)
	}
}
