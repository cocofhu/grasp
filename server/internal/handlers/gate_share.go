package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	sharehttp "github.com/cocofhu/grasp/internal/share/httpapi"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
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
	res, err := h.GateShare.Gate.Create(c.Request.Context(), c.Param("id"), c.Param("nodeId"), body.TTLTier, body.PermissionPreset, h.shareActor(c), h.shareOrigin(c))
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
	st, err := h.GateShare.Gate.Status(c.Request.Context(), c.Param("id"), c.Param("nodeId"))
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
	res, err := h.GateShare.Gate.Regenerate(c.Request.Context(), c.Param("id"), c.Param("nodeId"), h.shareActor(c), h.shareOrigin(c))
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
	if err := h.GateShare.Gate.Revoke(c.Request.Context(), c.Param("id"), c.Param("nodeId"), h.shareActor(c)); err != nil {
		writeShareErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": shareapi.StateRevoked})
}

func writeShareErr(c *gin.Context, err error) {
	sharehttp.WriteManagementError(c, err, writePublicError, writeLegacyError)
}
