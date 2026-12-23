package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

func TestNestedFailureDetailUsesReaderLanguageInHTTPAndWebSocket(t *testing.T) {
	cause := prompts.NewError(sandboxmsg.ErrorsSandboxNotRunning, prompts.Args{"Status": "stopped"})
	failure := prompts.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxRecoveryFailed, prompts.Args{"Detail": cause})
	wantMessage := prompts.Message(lang.EN, failure)
	for _, l := range lang.Supported {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Request.Header.Set("Accept-Language", string(l))
		writeErrorStatus(c, http.StatusServiceUnavailable, failure)
		var body apperr.Response
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantDetail := prompts.Message(l, cause)
		if w.Code != http.StatusServiceUnavailable || body.Code != apperr.SandboxRecoveryFailed || body.Message != wantMessage || body.Params["detail"] != wantDetail {
			t.Errorf("%s HTTP response: %d %s", l, w.Code, w.Body)
		}
		frame := errorFrame(l, failure)
		params, _ := frame["params"].(map[string]any)
		if frame["code"] != apperr.SandboxRecoveryFailed || frame["message"] != wantMessage || params["detail"] != wantDetail {
			t.Errorf("%s WebSocket rejection: %v", l, frame)
		}
	}
}
