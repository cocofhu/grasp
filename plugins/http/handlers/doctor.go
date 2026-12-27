package handlers

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

// DoctorSandbox provisions a short-lived sandbox through the product manager.
// It exists only for the local doctor and is protected by the same loopback
// token as the artifact diagnostic endpoint.
func (h *Handlers) DoctorSandbox(c *gin.Context) {
	if !h.AuthorizeDoctor(c) {
		return
	}
	if h.Sbx == nil || h.Sbx.Manager() == nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, sandboxcodes.SandboxServiceUnavailable, "sandbox service unavailable", nil))
		return
	}

	switch c.Request.Method {
	case http.MethodPost:
		id, err := h.Sbx.CreateDoctorSandbox(c.Request.Context())
		if err != nil {
			writeErrorStatus(c, http.StatusBadGateway, err)
			return
		}
		c.JSON(http.StatusCreated, sandboxapi.DoctorSandboxCreated{ID: id})
	case http.MethodDelete:
		id := strings.TrimSpace(c.Param("id"))
		if id == "" {
			writeError(c, apperr.New(http.StatusBadRequest, sandboxcodes.SandboxIDRequired, "sandbox id is required", nil))
			return
		}
		cleanupCtx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		if err := h.Sbx.DestroyDoctorSandbox(cleanupCtx, id); err != nil {
			writeErrorStatus(c, http.StatusBadGateway, err)
			return
		}
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusMethodNotAllowed)
	}
}

// AuthorizeDoctor restricts diagnostic routes to authenticated loopback requests.
func (*Handlers) AuthorizeDoctor(c *gin.Context) bool {
	if !isLoopbackRequest(c.Request) || !validDoctorToken(c.GetHeader("Authorization")) {
		writeError(c, errAuthenticationRequired)
		return false
	}
	return true
}

func validDoctorToken(header string) bool {
	want := os.Getenv("GRASP_DOCTOR_TOKEN")
	got := bearer(header)
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
