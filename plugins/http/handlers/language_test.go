package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
)

func TestNestedFailureDetailUsesReaderLanguageInHTTPResponses(t *testing.T) {
	cause := i18n.NewError(sandboxmsg.ErrorsSandboxNotRunning, i18n.Args{"Status": "stopped"})
	failure := apperr.APIError(http.StatusServiceUnavailable, sandboxmsg.ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": cause})
	wantMessage := i18n.Message(i18n.EN, failure)
	for _, l := range i18n.Supported {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Request.Header.Set("Accept-Language", string(l))
		writeErrorStatus(c, http.StatusServiceUnavailable, failure)
		var body apperr.Response
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantDetail := i18n.Message(l, cause)
		if w.Code != http.StatusServiceUnavailable || body.Code != sandboxcodes.SandboxRecoveryFailed || body.ID != "Sandbox.SandboxRecoveryFailed" || body.Kind != apperr.KindInternalError ||
			body.Message != wantMessage || body.Params["detail"] != wantDetail {
			t.Errorf("%s HTTP response: %d %s", l, w.Code, w.Body)
		}
		w = httptest.NewRecorder()
		coded, _ := gin.CreateTestContext(w)
		coded.Request = c.Request
		writeCodedError(coded, failure, gin.H{"retry": true})
		var frame apperr.Response
		if err := json.Unmarshal(w.Body.Bytes(), &frame); err != nil {
			t.Fatal(err)
		}

		if w.Code != http.StatusServiceUnavailable || frame.Code != sandboxcodes.SandboxRecoveryFailed || frame.ID != body.ID || frame.Kind != body.Kind ||
			frame.Message != wantMessage || frame.Params["detail"] != wantDetail {
			t.Errorf("%s coded HTTP error: %v", l, frame)
		}
	}
}
