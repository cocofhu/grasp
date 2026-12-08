package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/gin-gonic/gin"
)

func TestPublicReactErrorUsesSessionSentinels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err  error
		code int
		body string
	}{
		{fmt.Errorf("resolve producer: %w", engine.ErrUpstreamSessionGone), http.StatusOK, "session_cold"},
		{fmt.Errorf("restore session: %w", runtime.ErrNoParkedSession), http.StatusOK, "session_cold"},
		{errors.New("上游会话已不存在"), http.StatusBadRequest, "react_failed"},
		{errors.New("cold storage unavailable"), http.StatusBadRequest, "react_failed"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		(&Handlers{}).writePublicReactErr(c, tc.err)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("error %v yielded %d %s", tc.err, w.Code, w.Body)
		}
	}
}

func TestWorkspaceAgentsErrorUsesImportSentinels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err  error
		code int
	}{
		{fmt.Errorf("import failed: %w", agentcatalog.ErrWorkspaceImportMode), http.StatusBadRequest},
		{errors.New(agentcatalog.ErrWorkspaceImportMode.Error()), http.StatusInternalServerError},
		{fmt.Errorf("import failed: %w", agentcatalog.ErrWorkspaceBundleNestedZip), http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeWorkspaceAgentsError(c, tc.err)
		if w.Code != tc.code {
			t.Errorf("error %v yielded %d %s, want %d", tc.err, w.Code, w.Body, tc.code)
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeWorkspaceAgentsError(c, agentcatalog.ErrWorkspaceBundleNestedZip)
	if !strings.Contains(w.Body.String(), `"code":"`+string(apperr.BundleNestedZIP)+`"`) {
		t.Errorf("coded import error lost its code: %s", w.Body)
	}
}

func TestWriteReactReplyErrorSandboxBusy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeReactReplyError(c, &engine.SandboxBusyError{RunningOpID: "oid-1", Desynced: true})
	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	if body["code"] != "sandbox_busy" || body["runningOpId"] != "oid-1" {
		t.Fatalf("body=%s", w.Body.String())
	}
	if body["desynced"] != true {
		t.Fatalf("desynced=%v", body["desynced"])
	}
}

func TestWriteReactReplyErrorOther(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeReactReplyError(c, errors.New("仍有待确认问题或收尾未完成，无法确认并流转"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestWriteReactReplyErrorClarifyVisitEndedUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeReactReplyError(c, &engine.ClarifyVisitEndedError{AutoRetryOnResume: false})
	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	if body["code"] != "clarify_visit_ended" {
		t.Fatalf("code=%v body=%s", body["code"], w.Body.String())
	}
	if body["error"] != engine.ClarifyVisitEndedMessage {
		t.Fatalf("error=%v", body["error"])
	}
	if body["autoRetryOnResume"] != false {
		t.Fatalf("autoRetryOnResume=%v want false", body["autoRetryOnResume"])
	}
	if strings.Contains(w.Body.String(), "续跑后") {
		t.Fatalf("error text must not include resume hint: %s", w.Body.String())
	}
}

func TestWriteReactReplyErrorClarifyVisitEndedFirstMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeReactReplyError(c, &engine.ClarifyVisitEndedError{AutoRetryOnResume: true})
	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("json: %v", err)
	}
	if body["code"] != "clarify_visit_ended" || body["autoRetryOnResume"] != true {
		t.Fatalf("body=%s", w.Body.String())
	}
	if body["error"] != engine.ClarifyVisitEndedMessage {
		t.Fatalf("error=%v", body["error"])
	}
}
