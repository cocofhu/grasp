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
		"branch name of repository Demo must not contain spaces, | or ,", map[string]any{"repo": "Demo"})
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
	writeError(ctx, apperr.New(http.StatusNotFound, apperr.RepositoryNotFound, "repository not found", nil))
	var payload map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusNotFound || payload["code"] != string(apperr.RepositoryNotFound) || payload["message"] != payload["error"] {
		t.Fatalf("error response: %d %s", w.Code, w.Body)
	}
}

func TestWriteErrorLogsUncodedFailureAndReturnsSafeCode(t *testing.T) {
	cause := errors.New("会话已关闭")
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeError(ctx, cause)
	var payload map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusInternalServerError || payload["code"] != string(apperr.RequestFailed) || payload["error"] == cause.Error() || payload["message"] == "" {
		t.Fatalf("error response: %d %s", w.Code, w.Body)
	}
	if logged := ctx.Errors.Last(); logged == nil || logged.Err != cause {
		t.Fatalf("context errors = %v, want %v", ctx.Errors, cause)
	}
}

func TestWriteErrorStatusAppliesOnlyToUncodedErrors(t *testing.T) {
	coded := fmt.Errorf("start session: %w", apperr.New(http.StatusConflict, apperr.TurnChanged, "the current reply has changed; retry", nil))
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeErrorStatus(ctx, http.StatusBadRequest, coded)
	var payload apperr.Response
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusConflict || payload.Code != apperr.TurnChanged || len(ctx.Errors) != 0 {
		t.Fatalf("coded response: %d %s, context errors %v", w.Code, w.Body, ctx.Errors)
	}

	w = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(w)
	writeErrorStatus(ctx, http.StatusBadRequest, errors.New("仓库 p-1 没有绑定到这个项目"))
	var uncoded map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &uncoded); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest || uncoded["code"] != string(apperr.RequestInvalid) || uncoded["message"] != http.StatusText(http.StatusBadRequest) {
		t.Fatalf("uncoded response: %d %s", w.Code, w.Body)
	}
	if len(ctx.Errors) != 0 {
		t.Fatalf("context errors = %v, want none for a 4xx", ctx.Errors)
	}
}
