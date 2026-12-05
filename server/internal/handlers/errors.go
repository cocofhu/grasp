package handlers

import (
	"errors"
	"maps"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/gin-gonic/gin"
)

// writeError writes a coded error with its own status, or err's text as a
// 500. Uncoded text that can render itself renders in the reader's language.
func writeError(c *gin.Context, err error) {
	writeErrorStatus(c, http.StatusInternalServerError, err)
}

// writeErrorStatus is writeError with the status used for uncoded errors.
// errorLogger skips 4xx without c.Errors, so only server faults are attached,
// coded or not.
func writeErrorStatus(c *gin.Context, status int, err error) {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		status = failure.Status
	}
	if status >= http.StatusInternalServerError {
		_ = c.Error(err)
	}
	if failure != nil {
		c.JSON(status, failure.Response(requestLanguage(c)))
		return
	}
	c.JSON(status, gin.H{"error": prompts.Message(requestLanguage(c), err)})
}

// errorFrame carries err in a WebSocket frame the way writeError carries it in
// a response body, for a reader of language l.
func errorFrame(l lang.Tag, err error) map[string]any {
	var failure *apperr.Error
	if !errors.As(err, &failure) {
		return map[string]any{"message": prompts.Message(l, err)}
	}
	r := failure.Response(l)
	frame := map[string]any{"code": r.Code, "message": r.Message}
	if len(r.Params) > 0 {
		frame["params"] = r.Params
	}
	return frame
}

// writePublicError writes err the way public share pages read it: they take
// the code from error, and extra fields such as status sit beside it.
func writePublicError(c *gin.Context, err *apperr.Error, extra gin.H) {
	legacy, ok := publicLegacyCodes[err.Code]
	if !ok {
		legacy = err.Code
	}
	fields := gin.H{"error": legacy}
	maps.Copy(fields, extra)
	writeCodedError(c, err, fields)
}

// writeCodedError writes err as writeError does, with extra fields beside it.
func writeCodedError(c *gin.Context, err *apperr.Error, extra gin.H) {
	r := err.Response(requestLanguage(c))
	body := gin.H{"code": r.Code, "message": r.Message, "error": r.Error}
	if len(r.Params) > 0 {
		body["params"] = r.Params
	}
	maps.Copy(body, extra)
	c.JSON(err.Status, body)
}

// publicLegacyCodes keep the error field public pages and API clients have
// always read for codes that were later split by meaning.
var publicLegacyCodes = map[string]string{
	apperr.ShareReplyDenied:        "permission_denied",
	apperr.ShareLiveDenied:         "permission_denied",
	apperr.ShareCancelDenied:       "permission_denied",
	apperr.ShareProcessDenied:      "permission_denied",
	apperr.ShareDecisionDenied:     "permission_denied",
	apperr.SharePreviewUnsupported: "unsupported",
	apperr.ShareChatUnsupported:    "unsupported",
	apperr.SessionColdCancel:       "session_cold",
}

// Errors public share pages answer from several handlers.
var (
	errPublicCSRF              = apperr.New(http.StatusForbidden, apperr.CSRF, "request failed the security check", nil)
	errPublicNonce             = apperr.New(http.StatusForbidden, apperr.Nonce, "request failed the security check", nil)
	errPublicReplyDenied       = apperr.New(http.StatusForbidden, apperr.ShareReplyDenied, "this link does not allow replies", nil)
	errPublicLiveDenied        = apperr.New(http.StatusForbidden, apperr.ShareLiveDenied, "this link does not allow operating Live variants", nil)
	errPublicSessionCold       = apperr.New(http.StatusOK, apperr.SessionCold, "session has ended; only confirming is possible", nil)
	errPublicCancelCold        = apperr.New(http.StatusBadRequest, apperr.SessionColdCancel, "upstream session has ended and cannot be cancelled", nil)
	errPublicAuditMissing      = apperr.New(http.StatusBadRequest, apperr.AuditRequired, "name and comments are required", nil)
	errReviewSessionGone       = apperr.New(http.StatusBadRequest, apperr.ReviewSessionUnavailable, "upstream review session is unavailable", nil)
	errPublicVisitorRequired   = apperr.New(http.StatusBadRequest, apperr.VisitorRequired, "visitor identity is missing", nil)
	errPublicUnsupportedAction = apperr.New(http.StatusBadRequest, apperr.UnsupportedAction, "this review page only supports confirming", nil)
)
