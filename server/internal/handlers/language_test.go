package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestLiveValidationUsesTheSameCodeAndEnglishDiagnosticInBothLanguages(t *testing.T) {
	failure := prompts.NewError(prompts.LiveCandidatesCountMismatch, prompts.Args{"Want": 3, "Got": 2})
	frame := errorFrame(lang.EN, failure)
	if frame["code"] != apperr.LiveCandidatesCountMismatch || frame["message"] != prompts.Message(lang.EN, failure) {
		t.Fatalf("unexpected Live rejection frame: %v", frame)
	}
	for _, header := range []string{"en-US,en;q=0.9", "zh-CN"} {
		for _, public := range []bool{false, true} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			c.Request.Header.Set("Accept-Language", header)
			if public {
				(&Handlers{}).writePublicReactErr(c, fmt.Errorf("live: %w", failure))
			} else {
				writeReactReplyError(c, failure)
			}
			var got apperr.Response
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if w.Code != 400 || got.Code != apperr.LiveCandidatesCountMismatch || !strings.Contains(got.Message, "need 3 variants") || got.Params["want"] != float64(3) || got.Params["got"] != float64(2) {
				t.Errorf("public=%v language=%s: %d %s", public, header, w.Code, w.Body)
			}
		}
	}
}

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

func TestPublicQueueAndShutdownErrorsKeepTheirSpecificCodes(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   apperr.Code
	}{
		{fmt.Errorf("reorder: %w", chatsession.ErrDuplicateItemID), 400, apperr.QueueOrderDuplicate},
		{fmt.Errorf("remove: %w", chatsession.ErrNotFound), 400, apperr.TurnNotFound},
		{apperr.New(503, apperr.ServerHalting, "server is shutting down", nil), 503, apperr.ServerHalting},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		(&Handlers{}).writePublicReactErr(c, tc.err)
		var body apperr.Response
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != tc.status || body.Code != tc.code {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body)
		}
	}
}

func TestPublicReplyFailureHidesDiagnosticsAndPreservesEndedState(t *testing.T) {
	const private = "database: private workspace path"
	for _, tc := range []struct {
		err    error
		status int
	}{
		{errors.New(private), http.StatusBadRequest},
		{apperr.Wrap(errors.New(private), 500, apperr.RunReadFailed, "run lookup failed", nil), http.StatusInternalServerError},
		{apperr.Wrap(errors.New(private), 400, apperr.RequestInvalid, "request invalid", map[string]any{"detail": private}), http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		(&Handlers{}).writePublicReactErr(c, tc.err)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"react_failed"`) || strings.Contains(w.Body.String(), private) ||
			c.Errors.Last() == nil || !errors.Is(c.Errors.Last().Err, tc.err) || !strings.Contains(c.Errors.Last().Error(), private) {
			t.Fatalf("public error: %d %s, logged %v", w.Code, w.Body, c.Errors)
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	(&Handlers{}).writePublicReactErr(c, fmt.Errorf("review: %w", engine.ErrReactAlreadyDone))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"used"`) || !strings.Contains(w.Body.String(), `"code":"already_done"`) {
		t.Fatalf("ended review: %d %s", w.Code, w.Body)
	}
}
