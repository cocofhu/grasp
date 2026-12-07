package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share/compat/gateshare"

	"github.com/gin-gonic/gin"
)

var errShareUnavailable = apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "share unavailable", nil)

type createShareBody struct {
	TTLTier          string `json:"ttlTier"`
	PermissionPreset string `json:"permissionPreset"`
}

// shareOrigin mints gate/review share URL origins from this request's Host.
// Never prefer public_advertise (that remains for preview links) and
// never trust client X-Forwarded-Host. Scheme uses TLS / X-Forwarded-Proto.
func (h *Handlers) shareOrigin(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if fwd := strings.ToLower(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))); fwd == httpSchemeHTTP || fwd == httpSchemeHTTPS {
		scheme = fwd
	}
	return gateshare.PublicOriginFromRequest(scheme, c.Request.Host)
}

// trustedPublicHost is the CSRF comparison host: this request's Host.
// X-Forwarded-Host is ignored (untrusted). public_advertise is never used
// for CSRF origin comparison.
func (h *Handlers) trustedPublicHost(c *gin.Context) string {
	return strings.TrimSpace(c.Request.Host)
}

func (h *Handlers) shareActor(c *gin.Context) string {
	a := h.auditActorFromContext(c)
	if a.Unattributable {
		return ""
	}
	return a.Username
}

func (h *Handlers) CreateGateShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	var body createShareBody
	_ = c.ShouldBindJSON(&body)
	res, err := h.GateShare.Create(c.Param("id"), c.Param("nodeId"), body.TTLTier, body.PermissionPreset, h.shareActor(c), h.shareOrigin(c))
	if err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) GetGateShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	st, err := h.GateShare.Status(c.Param("id"), c.Param("nodeId"))
	if err != nil && !errors.Is(err, gateshare.ErrGateNotPending) && !errors.Is(err, gateshare.ErrRunEnded) && !errors.Is(err, gateshare.ErrUsedReadonly) {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, st)
}

func (h *Handlers) RegenGateShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	res, err := h.GateShare.Regenerate(c.Param("id"), c.Param("nodeId"), h.shareActor(c), h.shareOrigin(c))
	if err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *Handlers) RevokeGateShareLink(c *gin.Context) {
	if h.GateShare == nil {
		writeError(c, errShareUnavailable)
		return
	}
	if err := h.GateShare.Revoke(c.Param("id"), c.Param("nodeId"), h.shareActor(c)); err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": models.ShareLinkStateRevoked})
}

func writeShareErr(c *gin.Context, err error) {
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
