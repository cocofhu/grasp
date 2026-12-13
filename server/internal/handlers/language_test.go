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
)

func TestNestedValidationDetailUsesReaderLanguageInHTTPAndWebSocket(t *testing.T) {
	cause := prompts.NewError(prompts.GraphCapsRoundsNegative, nil)
	failure := prompts.NewError(prompts.GraphCapsInvalid, prompts.Args{"Agent": "reviewer", "Detail": cause})
	wantMessage := prompts.Message(lang.EN, failure)
	for _, l := range lang.Supported {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Request.Header.Set("Accept-Language", string(l))
		writeErrorStatus(c, http.StatusBadRequest, failure)
		var body apperr.Response
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantDetail := prompts.Message(l, cause)
		if w.Code != http.StatusBadRequest || body.Code != apperr.GraphCapsInvalid || body.Message != wantMessage || body.Params["detail"] != wantDetail {
			t.Errorf("%s HTTP response: %d %s", l, w.Code, w.Body)
		}
		frame := errorFrame(l, failure)
		params, _ := frame["params"].(map[string]any)
		if frame["code"] != apperr.GraphCapsInvalid || frame["message"] != wantMessage || params["detail"] != wantDetail {
			t.Errorf("%s WebSocket rejection: %v", l, frame)
		}
	}
}
