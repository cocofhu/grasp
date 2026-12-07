// Package httpapi maps share results onto the existing HTTP responses.
package httpapi

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

func WriteManagementError(c *gin.Context, err error, writePublicError func(*gin.Context, *apperr.Error, gin.H), writeLegacyError func(*gin.Context, *apperr.Error, string, gin.H)) {
	switch {
	case errors.Is(err, gateshare.ErrNoStandardAction):
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.NoStandardAction, "Add a standard approve or reject action before creating a temp link", nil), nil)
	case errors.Is(err, gateshare.ErrNotHumanGate):
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.NotHumanGate, "Temp approval links are only available for human_gate", nil), nil)
	case errors.Is(err, gateshare.ErrUsedReadonly):
		writePublicError(c, apperr.New(http.StatusConflict, apperr.UsedReadonly, "Approval already finished. A new link cannot be created", nil), gin.H{"state": models.ShareLinkStateUsed})
	case errors.Is(err, gateshare.ErrRunEnded):
		writePublicError(c, apperr.New(http.StatusConflict, apperr.RunEnded, "This run has ended", nil), nil)
	case errors.Is(err, gateshare.ErrGateNotPending):
		writePublicError(c, apperr.New(http.StatusNotFound, apperr.GateNotPending, "No pending gate", nil), nil)
	case errors.Is(err, gateshare.ErrInvalidTTL):
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.InvalidTTL, "Invalid expiry option", nil), nil)
	case errors.Is(err, gateshare.ErrInvalidPermissionPreset):
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.InvalidPermissionPreset, "Invalid permission preset", nil), nil)
	case errors.Is(err, gateshare.ErrPermissionDenied):
		writeLegacyError(c, apperr.New(http.StatusForbidden, apperr.SharePermissionDenied, "This link’s permission does not allow that action", nil), "permission_denied", nil)
	case errors.Is(err, gateshare.ErrNotActive):
		writeLegacyError(c, apperr.New(http.StatusConflict, apperr.ShareNotActive, "There is no active temp link", nil), "not_active", nil)
	case errors.Is(err, gateshare.ErrNotFound):
		writeLegacyError(c, apperr.New(http.StatusNotFound, apperr.ShareNotFound, "Temp link not found", nil), "not_found", nil)
	case errors.Is(err, gateshare.ErrNotReviewSession):
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.NotReviewSession, "Temp review links are only available for pending Inbox reviews, app preview, or clarification sessions", nil), nil)
	case errors.Is(err, gateshare.ErrReviewNotPending):
		writePublicError(c, apperr.New(http.StatusNotFound, apperr.ReviewNotPending, "No pending review", nil), nil)
	case errors.Is(err, gateshare.ErrReviewBusy):
		writePublicError(c, apperr.New(http.StatusConflict, apperr.ReviewBusy, "A review is in progress. Try again shortly", nil), nil)
	case errors.Is(err, gateshare.ErrReviewValidation):
		writePublicError(c, apperr.New(http.StatusConflict, apperr.ReviewValidationFailed, "Artifact validation failed. The link is still valid; try again later", nil), nil)
	default:
		_ = c.Error(err)
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.ShareFailed, "Temp link action failed. Please try again", nil), nil)
	}
}
