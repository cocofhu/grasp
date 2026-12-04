package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/gin-gonic/gin"
)

func TestWriteErrorPreservesStatusParamsAndLegacyMessage(t *testing.T) {
	cause := errors.New("invalid branch")
	failure := apperr.Wrap(cause, http.StatusBadRequest, apperr.BranchInvalidRepo,
		"分支名不能包含空格、| 或 ,（Demo）", map[string]any{"repo": "Demo"})
	wrapped := fmt.Errorf("create session: %w", failure)
	if !errors.Is(wrapped, cause) {
		t.Fatal("API failure lost its cause")
	}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeError(ctx, wrapped)
	var payload apperr.Response
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest || payload.Code != failure.Code || payload.Message != failure.Msg ||
		payload.Error != failure.Msg || payload.Params["repo"] != "Demo" {
		t.Fatalf("error response: %d %s", w.Code, w.Body)
	}
}

func TestWriteErrorPreservesTheLegacyShapeWithoutParams(t *testing.T) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeError(ctx, apperr.New(http.StatusNotFound, apperr.ProjectNotFound, "仓库不存在", nil))
	var payload map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusNotFound || payload["code"] != apperr.ProjectNotFound || payload["message"] != payload["error"] {
		t.Fatalf("error response: %d %s", w.Code, w.Body)
	}
}

func TestWriteErrorPreservesUncodedError(t *testing.T) {
	cause := errors.New("会话已关闭")
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeError(ctx, cause)
	var payload map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusInternalServerError || len(payload) != 1 || payload["error"] != cause.Error() {
		t.Fatalf("error response: %d %s", w.Code, w.Body)
	}
	if logged := ctx.Errors.Last(); logged == nil || logged.Err != cause {
		t.Fatalf("context errors = %v, want %v", ctx.Errors, cause)
	}
}
